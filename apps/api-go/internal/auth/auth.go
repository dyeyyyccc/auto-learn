// Package auth decides who is calling, by verifying a token the web app
// signed.
//
// This API has no user table, no session store and no way to authenticate
// anyone by itself. That is deliberate: it is the half that talks to models,
// and the half that should not hold people's credentials. It trusts one
// thing: a five-minute assertion signed with a secret only the web app shares,
// saying "this request is user X".
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/httpx"
)

// What the web app puts in the tokens it mints for this API.
const (
	TokenIssuer   = "auto-learn/web"
	TokenAudience = "auto-learn/api"
)

// Caller is who a request is from: the id the token asserted. There is
// nothing to look up, because this service has no user table.
type Caller struct {
	ID string `json:"id"`
}

type callerKey struct{}

// CallerFrom returns the caller RequireCaller admitted.
func CallerFrom(ctx context.Context) (Caller, bool) {
	caller, ok := ctx.Value(callerKey{}).(Caller)
	return caller, ok
}

// RequireCaller answers "who is this?" for routes about somebody's own data:
// 401 for anyone the web app has not vouched for.
//
// Opt-in per route, never global. By default every route is open, because a
// writer fixes a sentence without an account and that is the product working
// as intended.
func RequireCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, err := identify(r)
		if err != nil {
			httpx.JSON(w, http.StatusUnauthorized, map[string]any{
				"message":    err.Error(),
				"error":      "Unauthorized",
				"statusCode": http.StatusUnauthorized,
			})
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, caller)))
	})
}

// SignInRequired reports whether this deploy has switched the lock on. The
// one place the flag is read, so the guard and the boot log cannot disagree.
//
// Only the exact string "true" does. That fails open on a typo ("TRUE", "1",
// "yes" leave the API unlocked), which is the ruled trade-off: guessing what a
// malformed value meant is worse than a rule that fits in one line. The boot
// log warns about any other non-empty value so the typo is not silent.
//
// Read per request, so the lock follows the environment the process is
// actually running in.
func SignInRequired() bool {
	return os.Getenv("REQUIRE_SIGN_IN") == "true"
}

// SignedIn keeps strangers off the routes that spend the model key, and only
// when the deploy asks it to. It answers a different question from
// RequireCaller: not "who is this?" but "may this request spend money?".
//
// Every failure collapses to one sign_in_required body, whatever was wrong
// with the token. The web app has a single thing to do about all of them, and
// the real reason has already been logged here.
func SignedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !SignInRequired() {
			next.ServeHTTP(w, r)
			return
		}
		caller, err := identify(r)
		if err != nil {
			httpx.JSON(w, http.StatusUnauthorized, httpx.APIError{
				Code:    "sign_in_required",
				Message: "Sign in to use auto-learn here.",
			})
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, caller)))
	})
}

// identify verifies the request's token. The error's text is safe to send:
// it never says which part of a token failed, because that helps someone
// forge a better one. The reason is logged instead.
func identify(r *http.Request) (Caller, error) {
	token := bearer(r.Header.Get("Authorization"))
	if token == "" {
		return Caller{}, errors.New("Sign in to do that.")
	}

	secret := os.Getenv("API_JWT_SECRET")
	if secret == "" {
		// A missing secret is our fault, not the caller's, and it must never
		// read as "your token is bad": that sends someone to sign in again
		// forever.
		log.Print("[CallerGuard] API_JWT_SECRET is not set; no caller can be trusted.")
		return Caller{}, errors.New("Sign-in is not available right now.")
	}

	subject, err := verify(token, []byte(secret), time.Now())
	if err != nil {
		log.Printf("[CallerGuard] rejected a caller: %v", err)
		return Caller{}, errors.New("Sign in again to do that.")
	}
	return Caller{ID: subject}, nil
}

// bearer is strict about the scheme and case-insensitive about it. A header
// that is present but malformed is no token at all, and is never passed to
// the verifier as one.
func bearer(header string) string {
	scheme, token, _ := strings.Cut(header, " ")
	if !strings.EqualFold(scheme, "bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// verify checks everything that can be checked and returns the subject:
// signature, expiry, issuer, audience and a non-empty subject. The middle two
// because a correctly signed token minted for something else is still not
// permission to act here.
func verify(token string, secret []byte, now time.Time) (subject string, err error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("jwt malformed")
	}

	var header struct {
		Algorithm string `json:"alg"`
	}
	if !decodeSegment(parts[0], &header) {
		return "", errors.New("invalid token")
	}
	// Pinned, not read from the token and obeyed. A verifier that accepts
	// whatever algorithm the token's own header names lets the token choose a
	// weaker one than the server intended, or none at all.
	if header.Algorithm != "HS256" {
		return "", errors.New("invalid algorithm")
	}

	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) == 0 {
		return "", errors.New("invalid signature")
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return "", errors.New("invalid signature")
	}

	// Only now is anything in the payload believed.
	var claims struct {
		Subject   any `json:"sub"`
		Issuer    any `json:"iss"`
		Audience  any `json:"aud"`
		Expires   any `json:"exp"`
		NotBefore any `json:"nbf"`
	}
	if !decodeSegment(parts[1], &claims) {
		return "", errors.New("token carries no claims")
	}

	seconds := float64(now.Unix())
	if claims.NotBefore != nil {
		notBefore, ok := claims.NotBefore.(float64)
		if !ok {
			return "", errors.New("invalid nbf value")
		}
		if notBefore > seconds {
			return "", errors.New("jwt not active")
		}
	}
	if claims.Expires != nil {
		expires, ok := claims.Expires.(float64)
		if !ok {
			return "", errors.New("invalid exp value")
		}
		if seconds >= expires {
			return "", errors.New("jwt expired")
		}
	}
	if claims.Issuer != TokenIssuer {
		return "", errors.New("jwt issuer invalid")
	}
	if !audienceIncludes(claims.Audience, TokenAudience) {
		return "", errors.New("jwt audience invalid")
	}

	subject, _ = claims.Subject.(string)
	if subject == "" {
		return "", errors.New("token carries no subject")
	}
	return subject, nil
}

// The audience claim may be one name or a list of them.
func audienceIncludes(claim any, want string) bool {
	switch audience := claim.(type) {
	case string:
		return audience == want
	case []any:
		for _, name := range audience {
			if name == want {
				return true
			}
		}
	}
	return false
}

func decodeSegment(segment string, into any) bool {
	raw, err := base64.RawURLEncoding.DecodeString(segment)
	return err == nil && json.Unmarshal(raw, into) == nil
}
