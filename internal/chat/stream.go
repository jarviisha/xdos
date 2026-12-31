package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// maxEventLine bounds one line of a streamed response. A text delta is a
// few words and an audio delta a few kilobytes of base64; nothing
// legitimate comes near this.
const maxEventLine = 1 << 20

// event is one server-sent event as the model service streams them.
type event struct {
	Name string
	Data json.RawMessage
}

// readEvents delivers each event of a server-sent-event stream to fn, in
// order, until the stream ends, fn returns an error, or the context is
// done. The "[DONE]" sentinel ends the stream and is not delivered.
func readEvents(ctx context.Context, r io.Reader, fn func(event) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64<<10), maxEventLine)
	var ev event
	var data []string
	flush := func() error {
		if len(data) == 0 {
			ev = event{}
			return nil
		}
		joined := strings.Join(data, "\n")
		data = data[:0]
		name := ev.Name
		ev = event{}
		if joined == "[DONE]" {
			return io.EOF
		}
		return fn(event{Name: name, Data: json.RawMessage(joined)})
	}
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := scanner.Text()
		switch {
		case line == "":
			if err := flush(); err != nil {
				if errors.Is(err, io.EOF) {
					return nil
				}
				return err
			}
		case strings.HasPrefix(line, ":"):
			// A comment; keep-alives arrive this way.
		case strings.HasPrefix(line, "event:"):
			ev.Name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("model service: stream: %w", err)
	}
	if err := flush(); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// stepBuilder reassembles the steps of one streamed turn from their
// deltas, so that what the turn produced is the same value a whole
// response would have carried — thought signatures included, which is
// what the next turn has to send back.
type stepBuilder struct {
	steps []*Step
	text  map[int]*strings.Builder
	args  map[int]*strings.Builder
	sig   map[int]*strings.Builder
}

func newStepBuilder() *stepBuilder {
	return &stepBuilder{text: map[int]*strings.Builder{}, args: map[int]*strings.Builder{}, sig: map[int]*strings.Builder{}}
}

func (b *stepBuilder) start(index int, step Step) {
	for len(b.steps) <= index {
		b.steps = append(b.steps, nil)
	}
	s := step
	b.steps[index] = &s
}

func (b *stepBuilder) delta(index int, d streamDelta) {
	if index >= len(b.steps) || b.steps[index] == nil {
		return
	}
	switch d.Type {
	case "text":
		buf, ok := b.text[index]
		if !ok {
			buf = &strings.Builder{}
			b.text[index] = buf
		}
		buf.WriteString(d.Text)
	case "arguments_delta":
		buf, ok := b.args[index]
		if !ok {
			buf = &strings.Builder{}
			b.args[index] = buf
		}
		buf.WriteString(d.Arguments)
	case "thought_signature":
		buf, ok := b.sig[index]
		if !ok {
			buf = &strings.Builder{}
			b.sig[index] = buf
		}
		buf.WriteString(d.Signature)
	}
}

// finish returns the steps, each with its deltas folded in.
func (b *stepBuilder) finish() ([]Step, error) {
	out := make([]Step, 0, len(b.steps))
	for i, s := range b.steps {
		if s == nil {
			continue
		}
		if buf, ok := b.text[i]; ok {
			content, err := json.Marshal([]TextContent{{Type: "text", Text: buf.String()}})
			if err != nil {
				return nil, err
			}
			s.Content = content
		}
		if buf, ok := b.args[i]; ok {
			raw := json.RawMessage(buf.String())
			if !json.Valid(raw) {
				return nil, fmt.Errorf("model service: function arguments are not json: %s", excerpt(raw))
			}
			s.Arguments = raw
		}
		if buf, ok := b.sig[i]; ok {
			s.Signature = buf.String()
		}
		out = append(out, *s)
	}
	return out, nil
}

// streamDelta is what a step.delta event carries, in the parts read here.
type streamDelta struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Arguments string `json:"arguments"`
	Signature string `json:"signature"`
	// Audio, from the speech model.
	Data       string `json:"data"`
	MimeType   string `json:"mime_type"`
	SampleRate int    `json:"sample_rate"`
}

// Stream runs one turn as Complete does, but reports the model's text as
// it is produced, so that an answer can be shown and spoken while the
// model is still writing it. The interaction returned is the same as
// Complete's, reassembled from the stream.
func (g *Gemini) Stream(ctx context.Context, turn Turn, onText func(string)) (*Interaction, error) {
	if g.APIKey == "" {
		return nil, errors.New("model service: no api key")
	}
	body, err := json.Marshal(struct {
		Model  string     `json:"model"`
		Store  bool       `json:"store"`
		Stream bool       `json:"stream"`
		System string     `json:"system_instruction,omitempty"`
		Tools  []Function `json:"tools,omitempty"`
		Input  []Step     `json:"input"`
	}{
		Model:  g.Model,
		Store:  false,
		Stream: true,
		System: turn.System,
		Tools:  turn.Tools,
		Input:  turn.Input,
	})
	if err != nil {
		return nil, err
	}
	res, err := g.post(ctx, body, true)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	steps := newStepBuilder()
	var in Interaction
	err = readEvents(ctx, res.Body, func(ev event) error {
		var e struct {
			Type  string          `json:"event_type"`
			Index int             `json:"index"`
			Step  json.RawMessage `json:"step"`
			Delta json.RawMessage `json:"delta"`
			Inter json.RawMessage `json:"interaction"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(ev.Data, &e); err != nil {
			return fmt.Errorf("model service: stream: decode: %w", err)
		}
		switch e.Type {
		case "step.start":
			var s Step
			if err := json.Unmarshal(e.Step, &s); err != nil {
				return fmt.Errorf("model service: stream: step: %w", err)
			}
			steps.start(e.Index, s)
		case "step.delta":
			var d streamDelta
			if err := json.Unmarshal(e.Delta, &d); err != nil {
				return fmt.Errorf("model service: stream: delta: %w", err)
			}
			steps.delta(e.Index, d)
			if d.Type == "text" && onText != nil && d.Text != "" {
				onText(d.Text)
			}
		case "interaction.completed", "interaction.failed":
			if err := json.Unmarshal(e.Inter, &in); err != nil {
				return fmt.Errorf("model service: stream: interaction: %w", err)
			}
		case "error":
			msg := excerpt(ev.Data)
			if e.Error != nil && e.Error.Message != "" {
				msg = e.Error.Message
			}
			return &ServiceError{Status: http.StatusOK, Message: msg}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if in.Status == "failed" {
		msg := "interaction failed"
		if in.Error != nil && in.Error.Message != "" {
			msg = in.Error.Message
		}
		return nil, &ServiceError{Status: http.StatusOK, Message: msg}
	}
	in.Steps, err = steps.finish()
	if err != nil {
		return nil, err
	}
	return &in, nil
}

// post sends one request to the model service and returns a response
// whose status is 200; any other status is a ServiceError with the
// service's message.
func (g *Gemini) post(ctx context.Context, body []byte, stream bool) (*http.Response, error) {
	endpoint := g.Endpoint
	if endpoint == "" {
		endpoint = DefaultGeminiEndpoint
	}
	if stream {
		endpoint += "?alt=sse"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.APIKey)

	client := g.HTTP
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("model service: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, maxModelResponse))
		res.Body.Close()
		var in Interaction
		msg := excerpt(raw)
		if json.Unmarshal(raw, &in) == nil && in.Error != nil && in.Error.Message != "" {
			msg = in.Error.Message
		}
		return nil, &ServiceError{Status: res.StatusCode, Message: msg}
	}
	return res, nil
}
