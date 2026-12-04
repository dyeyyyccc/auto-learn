// Command api serves the auto-learn API.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/app"
)

func main() {
	// For a checkout. A host sets its variables itself and has no such file.
	loadEnvFile(".env")

	port := os.Getenv("PORT")
	if port == "" {
		port = "3001"
	}

	logBootState()

	server := &http.Server{
		Addr: ":" + port,
		Handler: app.New(app.Config{
			WebOrigin:  os.Getenv("WEB_ORIGIN"),
			Sessions:   sessionStore(),
			Dictionary: words(),
		}),
		// Bounds how long a client may take to send its headers. There is no
		// write timeout on purpose: the streamed routes stay open for as long
		// as a model is writing, and each bounds its own model call.
		ReadHeaderTimeout: 10 * time.Second,
	}

	// The host stops a deploy with SIGTERM. Requests in flight get to finish.
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		<-stop.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()

	log.Printf("[Bootstrap] API listening on http://localhost:%s", port)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("[Bootstrap] %v", err)
	}
}
