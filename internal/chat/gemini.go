package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// DefaultGeminiEndpoint is where the model is asked. Tests point a client at
// a fake instead.
const DefaultGeminiEndpoint = "https://generativelanguage.googleapis.com/v1beta/interactions"

// maxModelResponse bounds what is read back from the model service. An
// answer is a few kilobytes; the bound stops a broken upstream from holding
// the api in a read forever.
const maxModelResponse = 4 << 20

// Gemini asks the model service for one turn at a time, over plain HTTP.
// Every request is stateless — the whole conversation travels in the request
// and nothing is kept on the far side — so a deployment's figures are sent to
// be answered on, never to be stored.
type Gemini struct {
	APIKey   string
	Model    string
	Endpoint string
	HTTP     *http.Client
}

// Step is one entry of a conversation as the model service represents it:
// what the person said, what the model thought and answered, which function
// it called and what came back. Steps are passed through as they arrive
// because the service needs its own steps back unchanged — a thought step
// carries a signature that continues the model's reasoning on the next turn,
// and one that is edited or dropped breaks the chain.
type Step struct {
	Type string `json:"type"`

	// user_input
	Content json.RawMessage `json:"content,omitempty"`

	// thought
	Signature string `json:"signature,omitempty"`

	// function_call
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`

	// function_result
	CallID string        `json:"call_id,omitempty"`
	Result []TextContent `json:"result,omitempty"`

	// Anything the service adds that this code does not know is kept and
	// sent back, for the same reason thought steps are.
	Extra map[string]json.RawMessage `json:"-"`
}

// TextContent is the one kind of content the assistant sends and reads.
type TextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// knownStepFields are the keys Step names itself; everything else on a step
// goes to Extra.
var knownStepFields = map[string]bool{
	"type": true, "content": true, "signature": true, "id": true,
	"name": true, "arguments": true, "call_id": true, "result": true,
}

// UnmarshalJSON keeps the fields the code reads in their own places and every
// other field aside, so a step round-trips without loss.
func (s *Step) UnmarshalJSON(data []byte) error {
	type plain Step
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return err
	}
	*s = Step(p)
	for k, v := range all {
		if !knownStepFields[k] {
			if s.Extra == nil {
				s.Extra = map[string]json.RawMessage{}
			}
			s.Extra[k] = v
		}
	}
	return nil
}

// MarshalJSON is the inverse of UnmarshalJSON.
func (s Step) MarshalJSON() ([]byte, error) {
	type plain Step
	out, err := json.Marshal(plain(s))
	if err != nil {
		return nil, err
	}
	if len(s.Extra) == 0 {
		return out, nil
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(out, &all); err != nil {
		return nil, err
	}
	for k, v := range s.Extra {
		if _, taken := all[k]; !taken {
			all[k] = v
		}
	}
	return json.Marshal(all)
}

// UserStep is what a person typed, as a step.
func UserStep(text string) Step {
	content, _ := json.Marshal(text)
	return Step{Type: "user_input", Content: content}
}

// ResultStep answers one function call. The service takes the result as
// text; JSON is what the model reads best from it.
func ResultStep(call Step, result any) (Step, error) {
	body, err := json.Marshal(result)
	if err != nil {
		return Step{}, err
	}
	return Step{
		Type:   "function_result",
		Name:   call.Name,
		CallID: call.ID,
		Result: []TextContent{{Type: "text", Text: string(body)}},
	}, nil
}

// Text returns what a model_output step says, and nothing for other steps.
func (s Step) Text() string {
	if s.Type != "model_output" || len(s.Content) == 0 {
		return ""
	}
	var parts []TextContent
	if err := json.Unmarshal(s.Content, &parts); err != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// Function declares one thing the model may call.
type Function struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// Turn is one request to the model service and what it answered.
type Turn struct {
	System string
	Tools  []Function
	Input  []Step
}

// Interaction is the service's answer to one turn.
type Interaction struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Steps  []Step `json:"steps"`
	Usage  struct {
		TotalTokens  int `json:"total_tokens"`
		InputTokens  int `json:"total_input_tokens"`
		OutputTokens int `json:"total_output_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Calls returns the function calls the model made on this turn, in order.
func (in *Interaction) Calls() []Step {
	var calls []Step
	for _, s := range in.Steps {
		if s.Type == "function_call" {
			calls = append(calls, s)
		}
	}
	return calls
}

// Text joins what the model said on this turn.
func (in *Interaction) Text() string {
	var b strings.Builder
	for _, s := range in.Steps {
		b.WriteString(s.Text())
	}
	return strings.TrimSpace(b.String())
}

// ServiceError is an answer from the model service that is not a turn: a
// refused key, a model that does not exist, a quota that ran out.
type ServiceError struct {
	Status  int
	Message string
}

func (e *ServiceError) Error() string {
	return fmt.Sprintf("model service: %d %s", e.Status, e.Message)
}

// Complete runs one turn and returns what the model did with it.
func (g *Gemini) Complete(ctx context.Context, turn Turn) (*Interaction, error) {
	if g.APIKey == "" {
		return nil, errors.New("model service: no api key")
	}
	body, err := json.Marshal(struct {
		Model  string     `json:"model"`
		Store  bool       `json:"store"`
		System string     `json:"system_instruction,omitempty"`
		Tools  []Function `json:"tools,omitempty"`
		Input  []Step     `json:"input"`
	}{
		Model:  g.Model,
		Store:  false,
		System: turn.System,
		Tools:  turn.Tools,
		Input:  turn.Input,
	})
	if err != nil {
		return nil, err
	}

	res, err := g.post(ctx, body, false)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, maxModelResponse))
	if err != nil {
		return nil, fmt.Errorf("model service: read: %w", err)
	}

	var in Interaction
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("model service: decode: %w", err)
	}
	if in.Status == "failed" {
		msg := "interaction failed"
		if in.Error != nil && in.Error.Message != "" {
			msg = in.Error.Message
		}
		return nil, &ServiceError{Status: res.StatusCode, Message: msg}
	}
	return &in, nil
}

func excerpt(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
