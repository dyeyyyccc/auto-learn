package llm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Client makes the model calls. The zero value is ready to use: it reads the
// environment, uses http.DefaultClient and really waits between attempts.
//
// The environment is read at call time, not when the client is built, so a
// key set after start-up is seen.
type Client struct {
	// HTTP sends the requests. Nil means http.DefaultClient.
	HTTP *http.Client
	// Getenv reads configuration. Nil means os.Getenv.
	Getenv func(string) string
	// Sleep waits between attempts. Nil means a real wait that ends early if
	// the context does.
	Sleep func(ctx context.Context, d time.Duration) error
}

func (c *Client) env(name string) string {
	if c.Getenv != nil {
		return c.Getenv(name)
	}
	return os.Getenv(name)
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Failure policy. A provider that opens a connection and then stalls would
// otherwise hang the request until the platform kills it, with the reader
// watching a spinner the whole time, so every call has a deadline that covers
// all of its attempts.
const (
	// MaxRetries is for the calls a reader waits on with a page in front of
	// them.
	MaxRetries = 2
	// MaxRetriesVoice is for the calls where someone is watching a button or
	// has just stopped talking: silence that never ends is worse than an
	// error that does.
	MaxRetriesVoice = 1

	firstRetryDelay = 2 * time.Second
	// A provider may name its own wait; it is honoured up to this long.
	longestNamedWait = time.Minute
)

// request is one HTTP call to a provider, rebuilt for each attempt.
type request struct {
	url         string
	header      http.Header
	contentType string
	body        []byte
}

// statusError is a provider answering with something other than success.
type statusError struct {
	status int
	body   string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("the provider answered %d: %.200s", e.status, e.body)
}

// send makes the call, trying again after failures that another attempt can
// fix: no connection, a timeout, a conflict, a rate limit, or the provider
// being down. Waits double from two seconds unless the provider names its own.
// On success the caller owns the response body.
func (c *Client) send(ctx context.Context, r request, maxRetries int) (*http.Response, error) {
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}

	for attempt := 0; ; attempt++ {
		response, err := c.attempt(ctx, client, r)
		if err == nil {
			return response, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		var failed *statusError
		retryable := true
		var named http.Header
		if errors.As(err, &failed) {
			retryable = failed.status == http.StatusRequestTimeout ||
				failed.status == http.StatusConflict ||
				failed.status == http.StatusTooManyRequests ||
				failed.status >= 500
			named = response.Header
		}
		if !retryable || attempt >= maxRetries {
			return nil, err
		}
		if err := c.sleep(ctx, retryDelay(named, firstRetryDelay<<attempt, time.Now())); err != nil {
			return nil, err
		}
	}
}

// attempt returns the response with a nil error only on success. On a status
// failure the response is returned too, body already read, for its headers.
func (c *Client) attempt(ctx context.Context, client *http.Client, r request) (*http.Response, error) {
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(r.body))
	if err != nil {
		return nil, err
	}
	for name, values := range r.header {
		httpRequest.Header[name] = values
	}
	httpRequest.Header.Set("Content-Type", r.contentType)

	response, err := client.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= 200 && response.StatusCode <= 299 {
		return response, nil
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	return response, &statusError{status: response.StatusCode, body: string(body)}
}

// retryDelay is the wait before the next attempt: the provider's own, when it
// names one that is sane, otherwise the doubling one.
func retryDelay(header http.Header, backoff time.Duration, now time.Time) time.Duration {
	if header == nil {
		return backoff
	}
	named, ok := time.Duration(0), false
	if value := header.Get("Retry-After-Ms"); value != "" {
		if ms, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
			named, ok = time.Duration(ms*float64(time.Millisecond)), true
		}
	}
	if value := header.Get("Retry-After"); value != "" && !ok {
		if seconds, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
			named, ok = time.Duration(seconds*float64(time.Second)), true
		} else if at, err := http.ParseTime(value); err == nil {
			named, ok = at.Sub(now), true
		}
	}
	if ok && named >= 0 && (named < longestNamedWait || named < backoff) {
		return named
	}
	return backoff
}

// readAll reads a successful response body, with a ceiling no real answer
// comes near.
func readAll(response *http.Response) ([]byte, error) {
	defer response.Body.Close()
	const ceiling = 32 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, ceiling+1))
	if err != nil {
		return nil, fmt.Errorf("reading the provider's answer: %w", err)
	}
	if len(body) > ceiling {
		return nil, errors.New("the provider's answer is implausibly large")
	}
	return body, nil
}
