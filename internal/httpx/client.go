// Package httpx carries what every REST-shaped source needs and nothing that
// only one of them needs: rate limiting, retries, and a place to sign a
// request. Sources embed a Client; SQL and file-based sources never see it.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/time/rate"
)

// DefaultTimeout applies when a Client is built without its own http.Client.
const DefaultTimeout = 30 * time.Second

// MaxRetryAfter bounds how long a server may ask this client to wait. A
// source answering a rate limit with a delay measured in hours would
// otherwise park a scheduled run for that long while the scheduler keeps
// starting more of them.
const MaxRetryAfter = 2 * time.Minute

// errorBodyLimit bounds how much of a failed response is kept for the error
// message. An API that answers an outage with a megabyte of HTML should not
// put that megabyte in the job log.
const errorBodyLimit = 4 << 10

// Client is a struct to embed, not a base class to extend. Auth is a function
// rather than an interface because every system signs requests differently
// and there is nothing shared left to abstract.
type Client struct {
	HTTP    *http.Client
	Limiter *rate.Limiter       // nil means unlimited
	Auth    func(*http.Request) // nil means unauthenticated
	Retries int                 // attempts after the first; 0 means try once
	Backoff time.Duration       // base delay, doubled per attempt
}

// StatusError reports a response the server itself rejected.
type StatusError struct {
	Status int
	URL    string
	Body   string
}

func (e *StatusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("GET %s: http %d", e.URL, e.Status)
	}
	return fmt.Sprintf("GET %s: http %d: %s", e.URL, e.Status, e.Body)
}

// decodeError reports a response the server called a success and this client
// could not read. Repeating the request will not change that, and the value
// being decoded into has already been partly written.
type decodeError struct {
	URL string
	Err error
}

func (e *decodeError) Error() string { return fmt.Sprintf("GET %s: decode response: %v", e.URL, e.Err) }
func (e *decodeError) Unwrap() error { return e.Err }

// Retryable reports whether repeating the same request could plausibly
// succeed. Rate limiting and server faults are worth another attempt; a
// rejected request is a bug that retrying only multiplies.
func (e *StatusError) Retryable() bool {
	return e.Status == http.StatusTooManyRequests || e.Status >= 500
}

// GetJSON fetches url and decodes the response into out. A nil out discards
// the body. Every error names the URL, because a job that fails at 3am is
// diagnosed from its log line alone.
func (c *Client) GetJSON(ctx context.Context, url string, out any) error {
	backoff := c.Backoff
	if backoff <= 0 {
		backoff = time.Second
	}

	var lastErr error
	var wait time.Duration
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			if err := sleep(ctx, wait, lastErr); err != nil {
				return err
			}
		}

		retryAfter, err := c.attempt(ctx, url, out)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retryable(err) {
			return err
		}
		// A cancelled context is never worth retrying: the caller is gone.
		if ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}

		if retryAfter > MaxRetryAfter {
			return fmt.Errorf("server asked to wait %s, more than the %s this client will: %w",
				retryAfter.Round(time.Second), MaxRetryAfter, lastErr)
		}

		// Exponential from the base delay, but never shorter than the wait
		// the server asked for.
		wait = backoff << attempt
		if retryAfter > wait {
			wait = retryAfter
		}
	}
	return fmt.Errorf("after %d attempts: %w", c.Retries+1, lastErr)
}

// attempt performs one request. It returns the server's requested wait when
// the response carries one, so the caller can respect it instead of guessing.
func (c *Client) attempt(ctx context.Context, url string, out any) (time.Duration, error) {
	if c.Limiter != nil {
		if err := c.Limiter.Wait(ctx); err != nil {
			return 0, fmt.Errorf("GET %s: rate limiter: %w", url, err)
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, fmt.Errorf("GET %s: %w", url, err)
	}
	req.Header.Set("Accept", "application/json")
	if c.Auth != nil {
		c.Auth(req)
	}

	resp, err := c.client().Do(req)
	if err != nil {
		return 0, fmt.Errorf("GET %s: %w", url, err)
	}
	defer func() {
		// Drain before closing so the connection returns to the pool.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, errorBodyLimit))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyLimit))
		return parseRetryAfter(resp.Header.Get("Retry-After")), &StatusError{
			Status: resp.StatusCode,
			URL:    url,
			Body:   string(body),
		}
	}

	if out == nil {
		return 0, nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return 0, &decodeError{URL: url, Err: err}
	}
	return 0, nil
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: DefaultTimeout}
}

// retryable treats transport failures as worth repeating and lets a status
// response speak for itself.
func retryable(err error) bool {
	var status *StatusError
	if errors.As(err, &status) {
		return status.Retryable()
	}
	var decode *decodeError
	if errors.As(err, &decode) {
		return false
	}
	return !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

// parseRetryAfter reads both forms the header takes: a delay in seconds, or
// an absolute HTTP date.
func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if at, err := http.ParseTime(v); err == nil {
		if d := time.Until(at); d > 0 {
			return d
		}
	}
	return 0
}

func sleep(ctx context.Context, d time.Duration, cause error) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return errors.Join(cause, ctx.Err())
	}
}
