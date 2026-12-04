package httpx

import (
	"context"
	"encoding/json"
	"iter"
	"log"
	"net/http"
)

// NDJSON sends events one JSON object per line, as they happen.
//
// NDJSON rather than SSE because the streamed routes are POSTs: the text is
// the request body, and EventSource only issues GETs.
//
// Call it only after everything that can refuse has run. Once a byte of the
// body is out, a status code is no longer an option.
//
// events is given a context that is cancelled when the reader goes away, so
// an abandoned tab stops costing money mid-generation.
func NDJSON(w http.ResponseWriter, r *http.Request, events func(ctx context.Context) iter.Seq[any]) {
	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	// Proxies buffer by default, and a buffered stream is just a slower
	// version of the JSON route beside it.
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	ctx := r.Context()

	for event := range events(ctx) {
		if ctx.Err() != nil {
			return
		}
		line, err := json.Marshal(event)
		if err != nil {
			log.Printf("[ndjson] stream failed: %v", err)
			return
		}
		if _, err := w.Write(append(line, '\n')); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
}
