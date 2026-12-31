// Package chat answers questions about the figures in natural language. The
// assistant is a model with one function: run a query on the semantic layer
// with the asking person's own token. Every figure it gives comes back from
// that function, so the number in an answer is the number a tile would show,
// with the same scope and the same rules — the assistant defines nothing.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

const (
	// maxRounds bounds how many times the model may query before it has to
	// answer. A question needs one query, a ratio two, a comparison a few;
	// past this the model is going in circles, and it is told to answer
	// from what it has.
	maxRounds = 6

	// closingNudge is what the model is told when its queries are used up.
	// The turn that carries it declares no function, so the only thing the
	// model can do is answer.
	closingNudge = "You may run no more queries. Answer now from the results you have, and say plainly what you could not determine."

	// maxHistoryTurns is how many earlier questions travel with a new one.
	// Every turn is sent whole, query results included, so the bound is
	// what keeps a long conversation from growing without limit.
	maxHistoryTurns = 12

	// Row limits on a query the model writes: what it gets when it names
	// none, and the most it may ask for. The rows go back into the
	// conversation, where each costs on every later turn.
	defaultRowLimit = 100
	maxRowLimit     = 500

	// metaTTL is how long the semantic layer's model is reused before it is
	// read again. It changes on a deploy, not between two questions.
	metaTTL = 10 * time.Minute

	// runQuery is the one function the model has.
	runQuery = "run_query"

	// voiceOpening is added to the instruction when the answer will be
	// spoken. Written, the queries on screen show what the assistant is
	// doing while it looks; spoken, there is nothing but silence — the
	// figures take a few seconds to fetch — so it says what it is about
	// to do, and the voice starts on that rather than on the answer.
	voiceOpening = "\n# Speaking\n\nThis answer will be read aloud. Open with one short sentence saying what you are about to look up — under fifteen words, no figures in it — before your first query. Then answer as usual.\n"
)

// Assistant answers questions for one deployment.
type Assistant struct {
	Model *Gemini
	Cube  *Cube
	// Speech is what answers are spoken with. Nil means the deployment has
	// no voice and a request for one is answered in text alone.
	Speech *Speech
	// Configure, when set, is read at every question and overrides Model,
	// Speech and the instruction with what the deployment's administrator
	// has saved — so a change made in the interface takes effect on the
	// next question, not the next restart. Model still supplies the
	// endpoint and the client.
	Configure func(ctx context.Context) (Config, error)

	// Now is the clock, replaceable in tests. Nil means time.Now.
	Now func() time.Time

	metaMu sync.Mutex
	meta   *Meta
	metaAt time.Time
}

// Request is one question, with everything the answer depends on.
type Request struct {
	// Token is the asking person's own query token. Every query the
	// assistant runs carries it, which is what scopes the answer.
	Token string
	// History is the conversation so far, as the last reply returned it.
	History []Step
	// Message is the new question.
	Message string
	// DataUpdatedAt is when the data was last collected, so the assistant
	// can say what its figures are current to.
	DataUpdatedAt *time.Time
	// Voice names the voice to speak the answer in, or is empty for none.
	// It is honoured on Stream, where the sound has somewhere to go, and
	// only when the deployment has a speech model.
	Voice string
	// Style is how this person wants their answers.
	Style Style
	// User names the asking account in the log, and nowhere else.
	User string
}

// Listener receives an answer as it is produced: the text as the model
// writes it, each query as it runs, the reply the moment the text is
// complete, and the sound of the answer when a voice was asked for — which
// goes on after the reply, since the voice is slower than the writing.
type Listener interface {
	Text(delta string)
	Query(q RanQuery)
	Answered(r *Reply)
	Audio(a Audio)
}

// RanQuery is one query the assistant ran while answering, for the
// interface to show beside the answer and to open as a report.
type RanQuery struct {
	Query    Query  `json:"query"`
	RowCount int    `json:"rowCount"`
	Error    string `json:"error,omitempty"`
}

// Reply is the answer and what produced it.
type Reply struct {
	Answer  string     `json:"answer"`
	Queries []RanQuery `json:"queries"`
	// History is the conversation including this exchange, to send back
	// with the next question. Its contents are the model service's own
	// and are not for the interface to read.
	History []Step `json:"history"`
}

// Answer runs the question to an answer, delivered whole.
func (a *Assistant) Answer(ctx context.Context, req Request) (*Reply, error) {
	return a.run(ctx, req, nil)
}

// Stream runs the question to an answer, delivering it to the listener as
// it is produced — and spoken, when the request asks for a voice and the
// deployment has one. The reply returned at the end is the same as
// Answer's.
func (a *Assistant) Stream(ctx context.Context, req Request, l Listener) (*Reply, error) {
	return a.run(ctx, req, l)
}

func (a *Assistant) run(ctx context.Context, req Request, l Listener) (*Reply, error) {
	if req.Message == "" {
		return nil, errors.New("empty message")
	}
	model, speech, rules, err := a.configured(ctx)
	if err != nil {
		return nil, err
	}
	meta, err := a.currentMeta(ctx, req.Token)
	if err != nil {
		return nil, err
	}
	system := systemInstruction(meta, a.now(), req.DataUpdatedAt) + rules + req.Style.instruction()
	if l != nil && req.Voice != "" && speech != nil {
		system += voiceOpening
	}
	tools := []Function{runQueryFunction}

	input := append(trimHistory(req.History), UserStep(req.Message))
	reply := &Reply{Queries: []RanQuery{}}

	// The voice, when one is asked for and there is a speech model: fed
	// the text as it streams. The reply goes out the moment the text is
	// complete; the voice is made to finish before the run returns.
	var voice *speaker
	if l != nil && req.Voice != "" && speech != nil {
		chosen := *speech
		chosen.Voice = req.Voice
		voice = newSpeaker(ctx, &chosen, l.Audio)
		defer voice.abandon()
	}
	turn := func(t Turn) (*Interaction, error) {
		if l == nil {
			return model.Complete(ctx, t)
		}
		in, err := model.Stream(ctx, t, func(delta string) {
			l.Text(delta)
			if voice != nil {
				voice.write(delta)
			}
		})
		if voice != nil {
			// The turn's text is complete, whatever it ended on.
			voice.flush()
		}
		return in, err
	}
	finish := func(r *Reply) (*Reply, error) {
		if l != nil {
			l.Answered(r)
		}
		if voice != nil {
			if err := voice.close(); err != nil {
				// The answer was written and shown; only the sound is
				// missing, which is worth a line in the log and not an
				// error to the person.
				slog.Warn("assistant voice", "error", err)
			}
		}
		return r, nil
	}

	for round := 0; round < maxRounds; round++ {
		in, err := turn(Turn{System: system, Tools: tools, Input: input})
		if err != nil {
			return nil, err
		}
		input = append(input, in.Steps...)
		slog.Info("assistant turn", "round", round, "tokens", in.Usage.TotalTokens, "calls", len(in.Calls()))

		calls := in.Calls()
		if len(calls) == 0 {
			reply.Answer = in.Text()
			reply.History = input
			if reply.Answer == "" {
				return nil, errors.New("the model answered nothing")
			}
			return finish(reply)
		}
		for _, call := range calls {
			result, ran, err := a.call(ctx, req.Token, call)
			if err != nil {
				return nil, err
			}
			if ran != nil {
				reply.Queries = append(reply.Queries, *ran)
				if l != nil {
					l.Query(*ran)
				}
			}
			step, err := ResultStep(call, result)
			if err != nil {
				return nil, err
			}
			input = append(input, step)
		}
	}

	// The queries are used up and the model still wants another. One last
	// turn without the function: it answers with what it has, or says what
	// it could not find, and the person is told either way.
	input = append(input, UserStep(closingNudge))
	in, err := turn(Turn{System: system, Input: input})
	if err != nil {
		return nil, err
	}
	input = append(input, in.Steps...)
	slog.Info("assistant closing turn", "tokens", in.Usage.TotalTokens)
	reply.Answer = in.Text()
	reply.History = input
	if reply.Answer == "" {
		return nil, fmt.Errorf("no answer after %d queries", maxRounds)
	}
	return finish(reply)
}

// call runs one function call. What it returns is for the model to read; a
// query the semantic layer refused is an answer to the model, not an error
// to the person, because the model can fix its query. An error is something
// the model cannot fix: the semantic layer is unreachable, or the token was
// refused.
func (a *Assistant) call(ctx context.Context, token string, call Step) (result any, ran *RanQuery, err error) {
	if call.Name != runQuery {
		return map[string]string{"error": "unknown function " + call.Name}, nil, nil
	}
	q, err := parseQuery(call.Arguments)
	if err != nil {
		return map[string]string{"error": err.Error()}, nil, nil
	}
	ran = &RanQuery{Query: q}
	res, err := a.Cube.Load(ctx, token, q)
	var refused *QueryError
	switch {
	case errors.As(err, &refused):
		ran.Error = refused.Message
		return map[string]string{"error": refused.Message}, ran, nil
	case err != nil:
		return nil, nil, err
	}
	ran.RowCount = len(res.Rows)
	return map[string]any{"rowCount": len(res.Rows), "rows": res.Rows}, ran, nil
}

// configured is the model, the speech model and the added rules a
// question runs with: the fields as wired, unless Configure says
// otherwise.
func (a *Assistant) configured(ctx context.Context) (model *Gemini, speech *Speech, rules string, err error) {
	if a.Configure == nil {
		return a.Model, a.Speech, "", nil
	}
	cfg, err := a.Configure(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	if !cfg.Available() {
		return nil, nil, "", errors.New("the assistant is not configured")
	}
	m := *a.Model
	m.APIKey = cfg.APIKey
	m.Model = cfg.Model
	model = &m
	if cfg.Voice != "" && cfg.SpeechModel != "" {
		speech = &Speech{Model: model, SpeechModel: cfg.SpeechModel, Voice: cfg.Voice}
	}
	if text := strings.TrimSpace(cfg.Rules); text != "" {
		rules = "\n# Guidance from this deployment's administrator\n\n" + text + "\n"
	}
	return model, speech, rules, nil
}

func (a *Assistant) currentMeta(ctx context.Context, token string) (*Meta, error) {
	a.metaMu.Lock()
	defer a.metaMu.Unlock()
	if a.meta != nil && a.now().Sub(a.metaAt) < metaTTL {
		return a.meta, nil
	}
	meta, err := a.Cube.LoadMeta(ctx, token)
	if err != nil {
		return nil, err
	}
	a.meta = meta
	a.metaAt = a.now()
	return meta, nil
}

func (a *Assistant) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// trimHistory keeps the most recent turns, cut at a question so that no
// turn is sent half.
func trimHistory(history []Step) []Step {
	seen := 0
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Type == "user_input" {
			seen++
			if seen == maxHistoryTurns {
				return append([]Step(nil), history[i:]...)
			}
		}
	}
	return append([]Step(nil), history...)
}

// parseQuery reads the model's arguments as a query and settles the parts
// the model gets wrong or the schema could not say: the row limit, a date
// range written as a one-element list where the semantic layer wants a
// string, and the sort order, declared as a list because the model's schema
// language has no map, and sent as the pairs the semantic layer takes.
func parseQuery(args json.RawMessage) (Query, error) {
	var q Query
	if err := json.Unmarshal(args, &q); err != nil {
		return nil, fmt.Errorf("arguments are not a query: %v", err)
	}
	if q == nil {
		return nil, errors.New("arguments are not a query")
	}

	limit := defaultRowLimit
	if raw, ok := q["limit"]; ok {
		var n float64
		if err := json.Unmarshal(raw, &n); err != nil || n < 1 {
			return nil, errors.New("limit must be a positive number")
		}
		limit = int(n)
		if limit > maxRowLimit {
			limit = maxRowLimit
		}
	}
	q["limit"] = json.RawMessage(fmt.Sprint(limit))

	if raw, ok := q["timeDimensions"]; ok {
		var tds []map[string]any
		if err := json.Unmarshal(raw, &tds); err != nil {
			return nil, fmt.Errorf("timeDimensions: %v", err)
		}
		for _, td := range tds {
			if r, ok := td["dateRange"].([]any); ok && len(r) == 1 {
				td["dateRange"] = r[0]
			}
		}
		fixed, err := json.Marshal(tds)
		if err != nil {
			return nil, err
		}
		q["timeDimensions"] = fixed
	}

	if raw, ok := q["order"]; ok {
		var keys []struct {
			Member    string `json:"member"`
			Direction string `json:"direction"`
		}
		if err := json.Unmarshal(raw, &keys); err != nil {
			return nil, fmt.Errorf("order: %v", err)
		}
		pairs := make([][2]string, 0, len(keys))
		for _, k := range keys {
			if k.Direction != "asc" && k.Direction != "desc" {
				return nil, fmt.Errorf("order: direction %q is not asc or desc", k.Direction)
			}
			pairs = append(pairs, [2]string{k.Member, k.Direction})
		}
		fixed, err := json.Marshal(pairs)
		if err != nil {
			return nil, err
		}
		q["order"] = fixed
	}
	return q, nil
}

// runQueryFunction declares the query function to the model. The schema
// names the parts of a query the semantic layer takes; the meaning of each
// is in the instruction, next to the rules for using it.
var runQueryFunction = Function{
	Type:        "function",
	Name:        runQuery,
	Description: "Run one query on the semantic layer and return its rows. Every figure in an answer must come from a call to this function.",
	Parameters: json.RawMessage(`{
  "type": "object",
  "properties": {
    "measures": {
      "type": "array",
      "items": {"type": "string"},
      "description": "Measures to aggregate, as Cube.measure names."
    },
    "dimensions": {
      "type": "array",
      "items": {"type": "string"},
      "description": "Dimensions to group by, as Cube.dimension names."
    },
    "timeDimensions": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "dimension": {"type": "string", "description": "A time dimension, as Cube.dimension."},
          "granularity": {"type": "string", "description": "day, week, month, quarter or year. Omit for one total over the range."},
          "dateRange": {
            "type": "array",
            "items": {"type": "string"},
            "description": "Two ISO dates [from, to], or one relative expression such as \"last 3 months\" or \"this month\"."
          }
        },
        "required": ["dimension"]
      }
    },
    "filters": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "member": {"type": "string"},
          "operator": {"type": "string", "description": "equals, notEquals, contains, notContains, startsWith, endsWith, gt, gte, lt, lte, set, notSet, inDateRange, notInDateRange, beforeDate, afterDate."},
          "values": {"type": "array", "items": {"type": "string"}}
        },
        "required": ["member", "operator"]
      }
    },
    "order": {
      "type": "array",
      "description": "Sort order, first key first.",
      "items": {
        "type": "object",
        "properties": {
          "member": {"type": "string"},
          "direction": {"type": "string", "description": "asc or desc."}
        },
        "required": ["member", "direction"]
      }
    },
    "limit": {"type": "integer", "description": "Rows to return. Default 100, at most 500."}
  }
}`),
}
