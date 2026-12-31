package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAFailureIsSentAsOneMessage(t *testing.T) {
	var got Event
	var contentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode: %v", err)
		}
	}))
	defer server.Close()

	notify := &Notifier{URL: server.URL, Deployment: "acme"}
	if !notify.Configured() {
		t.Fatal("a notifier with a url says it is not configured")
	}
	if err := notify.Failed(context.Background(), "collection", "request 7", "invoice: http 502\nand more"); err != nil {
		t.Fatalf("Failed: %v", err)
	}

	if contentType != "application/json" {
		t.Errorf("content type %q", contentType)
	}
	if got.Deployment != "acme" || got.Kind != "collection" || got.Subject != "request 7" {
		t.Fatalf("event %+v", got)
	}
	// The one line a chat room shows, with the first line of the error and
	// not the whole of it.
	if !strings.Contains(got.Text, "acme") || !strings.Contains(got.Text, "http 502") {
		t.Errorf("text %q", got.Text)
	}
	if strings.Contains(got.Text, "and more") {
		t.Errorf("the whole error is in the one-line text: %q", got.Text)
	}
	if got.At.IsZero() {
		t.Error("the event has no time")
	}
}

// Every deployment that has not asked to be told says nothing, and saying
// nothing is not an error.
func TestNoWebhookSendsNothing(t *testing.T) {
	var notify *Notifier
	if notify.Configured() {
		t.Error("a nil notifier claims to be configured")
	}
	if err := notify.Failed(context.Background(), "build", "", "boom"); err != nil {
		t.Errorf("Failed: %v", err)
	}
	if err := (&Notifier{URL: "  "}).Failed(context.Background(), "build", "", "boom"); err != nil {
		t.Errorf("Failed: %v", err)
	}
}

// A receiver that refuses is reported to the caller, which logs it. Nothing
// about the run depends on the message arriving.
func TestARefusedMessageIsAnErrorToLog(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	err := (&Notifier{URL: server.URL, Deployment: "acme"}).Failed(context.Background(), "build", "build 3", "")
	if err == nil {
		t.Fatal("a refusal was not reported")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error %v", err)
	}
}

// The run this reports on may have been cancelled — and a cancelled run is
// exactly the one worth reporting.
func TestACancelledRunStillReports(t *testing.T) {
	sent := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		sent <- struct{}{}
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (&Notifier{URL: server.URL, Deployment: "acme"}).Failed(ctx, "collection", "", "interrupted"); err != nil {
		t.Fatalf("Failed: %v", err)
	}
	select {
	case <-sent:
	default:
		t.Error("nothing was sent for a cancelled run")
	}
}
