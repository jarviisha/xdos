package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestGetJSONDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Auth hook did not sign the request, got %q", got)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"1"}]}`))
	}))
	defer srv.Close()

	c := &Client{Auth: func(r *http.Request) { r.Header.Set("Authorization", "Bearer secret") }}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.GetJSON(context.Background(), srv.URL, &out); err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if len(out.Data) != 1 || out.Data[0].ID != "1" {
		t.Fatalf("decoded %+v", out)
	}
}

func TestGetJSONRetriesServerFaults(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := &Client{Retries: 3, Backoff: time.Millisecond}
	if err := c.GetJSON(context.Background(), srv.URL, nil); err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("made %d attempts, want 3", got)
	}
}

func TestGetJSONDoesNotRetryRejections(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("no such entity"))
	}))
	defer srv.Close()

	c := &Client{Retries: 3, Backoff: time.Millisecond}
	err := c.GetJSON(context.Background(), srv.URL, nil)
	if err == nil {
		t.Fatal("404 reported success")
	}
	var status *StatusError
	if !errors.As(err, &status) || status.Status != http.StatusNotFound {
		t.Fatalf("error %v is not a 404 StatusError", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("made %d attempts, want 1: a rejected request is a bug, not a fault", got)
	}
}

func TestGetJSONGivesUp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := &Client{Retries: 2, Backoff: time.Millisecond}
	err := c.GetJSON(context.Background(), srv.URL, nil)
	if err == nil {
		t.Fatal("exhausted retries reported success")
	}
	var status *StatusError
	if !errors.As(err, &status) || status.Status != http.StatusTooManyRequests {
		t.Fatalf("final error lost the status: %v", err)
	}
}

func TestGetJSONDoesNotRetryAnUnreadableBody(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("<html>gateway error</html>"))
	}))
	defer srv.Close()

	c := &Client{Retries: 3, Backoff: time.Millisecond}
	var out struct {
		Data []string `json:"data"`
	}
	if err := c.GetJSON(context.Background(), srv.URL, &out); err == nil {
		t.Fatal("an unreadable body reported success")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("made %d attempts, want 1: repeating will not make the body parse", got)
	}
}

func TestGetJSONGivesUpWhenAskedToWaitTooLong(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "86400")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := &Client{Retries: 3, Backoff: time.Millisecond}
	start := time.Now()
	err := c.GetJSON(context.Background(), srv.URL, nil)
	if err == nil {
		t.Fatal("a day-long wait reported success")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("waited %s before giving up", elapsed)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("made %d attempts, want 1", got)
	}
	var status *StatusError
	if !errors.As(err, &status) {
		t.Errorf("error lost the response it came from: %v", err)
	}
}

func TestGetJSONWaitsAsLongAsAskedWithinTheCap(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := &Client{Retries: 2, Backoff: time.Millisecond}
	start := time.Now()
	if err := c.GetJSON(context.Background(), srv.URL, nil); err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if elapsed := time.Since(start); elapsed < time.Second {
		t.Errorf("waited %s, less than the second the server asked for", elapsed)
	}
}

func TestGetJSONStopsOnCancelledContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	c := &Client{Retries: 5, Backoff: time.Hour, Limiter: rate.NewLimiter(rate.Every(time.Second), 1)}
	start := time.Now()
	if err := c.GetJSON(ctx, srv.URL, nil); err == nil {
		t.Fatal("cancelled context reported success")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("took %s to notice cancellation", elapsed)
	}
}

func TestParseRetryAfter(t *testing.T) {
	if got := parseRetryAfter("12"); got != 12*time.Second {
		t.Errorf("seconds form: got %s", got)
	}
	if got := parseRetryAfter(time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)); got != 0 {
		t.Errorf("date in the past: got %s, want 0", got)
	}
	if got := parseRetryAfter(""); got != 0 {
		t.Errorf("absent header: got %s, want 0", got)
	}
	if got := parseRetryAfter("-5"); got != 0 {
		t.Errorf("negative seconds: got %s, want 0", got)
	}
}
