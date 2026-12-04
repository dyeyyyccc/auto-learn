package httpx

import (
	"net/http"
	"strconv"
)

// CORS allows exactly one origin: the web app's.
//
// The answers follow Hono's middleware, which the web app has been talking to:
// the allow-origin header is sent only to that origin, Vary is always sent so
// a cache never serves one origin's answer to another, and a preflight is a
// 204 that echoes the headers the browser asked to send.
func CORS(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if r.Header.Get("Origin") == origin {
			h.Set("Access-Control-Allow-Origin", origin)
		}
		h.Add("Vary", "Origin")

		if r.Method != http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}

		h.Set("Access-Control-Allow-Methods", "GET,HEAD,PUT,POST,DELETE,PATCH,QUERY")
		if asked := r.Header.Get("Access-Control-Request-Headers"); asked != "" {
			h.Set("Access-Control-Allow-Headers", asked)
			h.Add("Vary", "Access-Control-Request-Headers")
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// LimitBody refuses a request whose body is larger than max bytes, so what a
// single request can cost stays bounded. tooLarge writes the refusal.
//
// A declared Content-Length is refused before anything is read. A body with
// no declared length is cut off at the limit, and the handler's read fails.
func LimitBody(max int64, tooLarge http.HandlerFunc, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > max {
			tooLarge(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, max)
		next.ServeHTTP(w, r)
	})
}

// PayloadTooLarge is the refusal for every route but /dictate, which has its
// own wording.
func PayloadTooLarge(w http.ResponseWriter, _ *http.Request) {
	JSON(w, http.StatusRequestEntityTooLarge, map[string]any{
		"statusCode": http.StatusRequestEntityTooLarge,
		"message":    "Payload Too Large",
	})
}

// RetryAfter sets the header in whole seconds.
func RetryAfter(w http.ResponseWriter, seconds int) {
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
}
