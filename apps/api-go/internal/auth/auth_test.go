package auth_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"hash"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/auth"
)

const secret = "the-secret-the-web-app-signs-with"

func segment(v any) string {
	b, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(b)
}

func sign(newHash func() hash.Hash, key, signing string) string {
	mac := hmac.New(newHash, []byte(key))
	mac.Write([]byte(signing))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// token signs claims the way the web app does. A nil claim is left out.
func token(key string, claims map[string]any) string {
	signing := segment(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." + segment(claims)
	return signing + "." + sign(sha256.New, key, signing)
}

func valid() map[string]any {
	return map[string]any{
		"sub": "user-123",
		"iss": auth.TokenIssuer,
		"aud": auth.TokenAudience,
		"exp": time.Now().Add(5 * time.Minute).Unix(),
	}
}

func with(claims map[string]any, key string, value any) map[string]any {
	if value == nil {
		delete(claims, key)
	} else {
		claims[key] = value
	}
	return claims
}

// me is a route behind RequireCaller that answers with who it admitted.
func me(authorization string) *httptest.ResponseRecorder {
	handler := auth.RequireCaller(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, _ := auth.CallerFrom(r.Context())
		_ = json.NewEncoder(w).Encode(caller)
	}))
	request := httptest.NewRequest(http.MethodGet, "/me", nil)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestRequireCallerAdmitsACallerTheWebAppVouchedFor(t *testing.T) {
	t.Setenv("API_JWT_SECRET", secret)

	// The scheme in any casing, because clients differ.
	for _, scheme := range []string{"Bearer", "bearer", "BEARER"} {
		response := me(scheme + " " + token(secret, valid()))
		if response.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", scheme, response.Code, response.Body)
		}
		if got := strings.TrimSpace(response.Body.String()); got != `{"id":"user-123"}` {
			t.Errorf("%s: answered %s", scheme, got)
		}
	}

	// An audience may be a list.
	if got := me("Bearer " + token(secret, with(valid(), "aud", []string{"other", auth.TokenAudience}))).Code; got != http.StatusOK {
		t.Errorf("a list of audiences including ours: status %d", got)
	}
}

func TestRequireCallerRefuses(t *testing.T) {
	t.Setenv("API_JWT_SECRET", secret)

	good := token(secret, valid())
	parts := strings.Split(good, ".")

	// A token that names its own algorithm, and is correctly signed with it.
	hs512 := segment(map[string]string{"alg": "HS512", "typ": "JWT"}) + "." + segment(valid())
	hs512 += "." + sign(sha512.New, secret, hs512)
	// "none": no signature at all.
	unsigned := segment(map[string]string{"alg": "none", "typ": "JWT"}) + "." + segment(valid()) + "."
	// The payload swapped for another user's, the signature kept.
	swapped := parts[0] + "." + segment(with(valid(), "sub", "someone-else")) + "." + parts[2]

	const signIn, signInAgain = "Sign in to do that.", "Sign in again to do that."
	cases := []struct {
		name, authorization, message string
	}{
		{"a request with no authorization header", "", signIn},
		{"a header that is not a bearer token", "Basic abc", signIn},
		{"a bearer scheme with nothing after it", "Bearer ", signIn},
		{"a bare token with no scheme", good, signIn},
		{"a token signed with the wrong secret", "Bearer " + token("a-secret-we-have-never-seen", valid()), signInAgain},
		{"a token that has expired", "Bearer " + token(secret, with(valid(), "exp", time.Now().Add(-time.Minute).Unix())), signInAgain},
		{"a token that is not valid yet", "Bearer " + token(secret, with(valid(), "nbf", time.Now().Add(time.Hour).Unix())), signInAgain},
		{"a token whose expiry is not a time", "Bearer " + token(secret, with(valid(), "exp", "tomorrow")), signInAgain},
		{"a token meant for another audience", "Bearer " + token(secret, with(valid(), "aud", "something/else")), signInAgain},
		{"a token with no audience", "Bearer " + token(secret, with(valid(), "aud", nil)), signInAgain},
		{"a token from another issuer", "Bearer " + token(secret, with(valid(), "iss", "someone/else")), signInAgain},
		{"a token that names nobody", "Bearer " + token(secret, with(valid(), "sub", nil)), signInAgain},
		{"a token whose subject is empty", "Bearer " + token(secret, with(valid(), "sub", "")), signInAgain},
		{"a token signed with an algorithm we did not choose", "Bearer " + hs512, signInAgain},
		{"a token that claims to need no signature", "Bearer " + unsigned, signInAgain},
		{"a token whose payload was swapped", "Bearer " + swapped, signInAgain},
		{"a token with its signature removed", "Bearer " + parts[0] + "." + parts[1] + ".", signInAgain},
		{"something that is not a token", "Bearer not.a.token", signInAgain},
		{"something with too few parts", "Bearer abc", signInAgain},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			response := me(c.authorization)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status %d: %s", response.Code, response.Body)
			}
			var body map[string]any
			_ = json.Unmarshal(response.Body.Bytes(), &body)
			// The same words whatever failed: saying which part of a token
			// was wrong helps someone forge a better one.
			if body["message"] != c.message || body["error"] != "Unauthorized" || body["statusCode"] != 401.0 {
				t.Errorf("answered %s", response.Body)
			}
		})
	}
}

func TestRequireCallerRefusesEveryoneWhenTheSecretIsNotConfigured(t *testing.T) {
	t.Setenv("API_JWT_SECRET", "")

	response := me("Bearer " + token(secret, valid()))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", response.Code)
	}
	// Not "sign in again": that would send someone round in a circle over
	// something only we can fix.
	if !strings.Contains(response.Body.String(), "Sign-in is not available right now.") {
		t.Errorf("answered %s", response.Body)
	}

	// And an empty secret must not verify a token signed with an empty key.
	if got := me("Bearer " + token("", valid())).Code; got != http.StatusUnauthorized {
		t.Errorf("a token signed with an empty key: status %d", got)
	}
}

func spend(authorization string) *httptest.ResponseRecorder {
	handler := auth.SignedIn(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodPost, "/propose", nil)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestSignedInIsOpenUnlessTheDeployLocksIt(t *testing.T) {
	t.Setenv("API_JWT_SECRET", secret)

	// Unset, and every near-miss: only the exact string locks.
	for _, value := range []string{"", "TRUE", "1", "yes", "True", " true"} {
		t.Setenv("REQUIRE_SIGN_IN", value)
		if got := spend("").Code; got != http.StatusNoContent {
			t.Errorf("REQUIRE_SIGN_IN=%q: status %d, want the route", value, got)
		}
	}
}

func TestSignedInLocksTheRouteWhenAsked(t *testing.T) {
	t.Setenv("API_JWT_SECRET", secret)
	t.Setenv("REQUIRE_SIGN_IN", "true")

	const want = `{"code":"sign_in_required","message":"Sign in to use auto-learn here."}`

	// One body for every failure, whatever was wrong.
	for name, authorization := range map[string]string{
		"no token":     "",
		"a bad token":  "Bearer " + token("a-secret-we-have-never-seen", valid()),
		"an old token": "Bearer " + token(secret, with(valid(), "exp", time.Now().Add(-time.Minute).Unix())),
		"not a bearer": "Basic abc",
	} {
		response := spend(authorization)
		if response.Code != http.StatusUnauthorized || response.Body.String() != want {
			t.Errorf("%s: %d %s", name, response.Code, response.Body)
		}
	}

	if got := spend("Bearer " + token(secret, valid())).Code; got != http.StatusNoContent {
		t.Errorf("a signed-in caller: status %d, want the route", got)
	}

	// A server missing its secret is locked too, in the same words.
	t.Setenv("API_JWT_SECRET", "")
	if response := spend("Bearer " + token(secret, valid())); response.Code != http.StatusUnauthorized || response.Body.String() != want {
		t.Errorf("no secret: %d %s", response.Code, response.Body)
	}
}
