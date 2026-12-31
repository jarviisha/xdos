// Package alert sends one message to one place when something this
// deployment does fails. It is the only part of the system that speaks
// outward on its own: everything else waits to be asked.
package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// How long a notification may take before it is given up on, and how much of
// an error is carried. A failed build's output is thousands of lines and
// belongs in the log the operator already has; what a message is for is
// knowing to go and read it.
const (
	timeout     = 10 * time.Second
	maxDetail   = 2000
	contentType = "application/json"
)

// Event is what happened. Kind is the shape of the thing that failed —
// "collection" or "build" — and Subject is which one.
type Event struct {
	Deployment string    `json:"deployment"`
	Kind       string    `json:"kind"`
	Subject    string    `json:"subject,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	At         time.Time `json:"at"`
	// Text is the whole of it in one line, for a receiver that shows a
	// message rather than reading fields — which is most of them.
	Text string `json:"text"`
}

// Notifier posts to one url. A notifier with no url says nothing, which is
// every deployment that has not asked to be told.
type Notifier struct {
	URL        string
	Deployment string
	Client     *http.Client
}

// Configured reports whether anything would be sent.
func (n *Notifier) Configured() bool { return n != nil && strings.TrimSpace(n.URL) != "" }

// Failed sends one message about something that did not work.
//
// It returns an error only so that a caller can log it. Nothing about a run
// depends on the message arriving: a deployment whose webhook is down has one
// problem, and turning that into two by failing the run would be the wrong
// trade every time.
func (n *Notifier) Failed(ctx context.Context, kind, subject, detail string) error {
	if !n.Configured() {
		return nil
	}
	if len(detail) > maxDetail {
		detail = detail[:maxDetail] + "…"
	}
	event := Event{
		Deployment: n.Deployment,
		Kind:       kind,
		Subject:    subject,
		Detail:     detail,
		At:         time.Now().UTC(),
	}
	event.Text = line(event)

	body, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("alert: %w", err)
	}

	// A context of its own: the run this reports on may have been cancelled,
	// and a cancelled run is exactly the one worth reporting.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.URL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("alert: %w", err)
	}
	req.Header.Set("Content-Type", contentType)

	client := n.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("alert: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("alert: %s answered %s", n.URL, res.Status)
	}
	return nil
}

// line is the message as one sentence, because the common receiver — a chat
// room — shows a string and ignores the rest.
func line(e Event) string {
	out := e.Deployment + ": " + e.Kind + " failed"
	if e.Subject != "" {
		out += " (" + e.Subject + ")"
	}
	if e.Detail != "" {
		out += " — " + firstLine(e.Detail)
	}
	return out
}

func firstLine(text string) string {
	if cut := strings.IndexByte(text, '\n'); cut >= 0 {
		return strings.TrimSpace(text[:cut])
	}
	return strings.TrimSpace(text)
}
