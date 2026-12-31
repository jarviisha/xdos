package chat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeModel plays the model service: it answers each turn from a script and
// keeps every request it saw.
type fakeModel struct {
	mu       sync.Mutex
	script   []string
	requests []map[string]json.RawMessage
}

func (f *fakeModel) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "k-test" {
			t.Errorf("model request without the api key")
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("model request body: %v", err)
		}
		f.mu.Lock()
		f.requests = append(f.requests, body)
		var answer string
		if len(f.script) > 0 {
			answer, f.script = f.script[0], f.script[1:]
		}
		f.mu.Unlock()
		if answer == "" {
			http.Error(w, `{"error":{"message":"script ran out"}}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answer))
	}
}

const (
	callsQuery = `{"id":"i1","status":"requires_action","steps":[
		{"type":"thought","signature":"sig-1","novel":{"kept":true}},
		{"type":"function_call","id":"call_1","name":"run_query","arguments":{"measures":["Sales.net_revenue"],"timeDimensions":[{"dimension":"Sales.revenue_date","dateRange":["last month"]}],"order":[{"member":"Sales.net_revenue","direction":"desc"}]}}
	],"usage":{"total_tokens":100}}`
	answers = `{"id":"i2","status":"completed","steps":[
		{"type":"thought","signature":"sig-2"},
		{"type":"model_output","content":[{"type":"text","text":"Doanh thu tháng trước là 1,2 tỷ."}]}
	],"usage":{"total_tokens":120}}`
)

// fakeCube plays the semantic layer: a meta with two cubes, and a load that
// answers "Continue wait" once and then rows, refusing any token but the
// expected one.
func fakeCube(t *testing.T, token string, loads *[]Query) http.HandlerFunc {
	waited := false
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != token {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"Invalid token"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/cubejs-api/v1/meta":
			if r.URL.Query().Get("extended") != "true" {
				t.Errorf("meta asked without extended=true, which is where the joins are")
			}
			_, _ = w.Write([]byte(`{"cubes":[
				{"name":"Sales","description":"One row per document line.","joins":[{"name":"Customers"}],
				 "measures":[{"name":"Sales.net_revenue","type":"number","description":"Revenue on every line."}],
				 "dimensions":[{"name":"Sales.revenue_date","type":"time"},{"name":"Sales.invoice_line_id","type":"string","public":false}]},
				{"name":"Customers","measures":[],"dimensions":[{"name":"Customers.segment","type":"string"}]}
			]}`))
		case "/cubejs-api/v1/load":
			var body struct {
				Query Query `json:"query"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("load body: %v", err)
			}
			*loads = append(*loads, body.Query)
			if !waited {
				waited = true
				_, _ = w.Write([]byte(`{"error":"Continue wait"}`))
				return
			}
			if strings.Contains(string(body.Query["measures"]), "Refused") {
				_, _ = w.Write([]byte(`{"error":"ReceivablesAging holds one row per snapshot and cannot be summed across them"}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"Sales.net_revenue":"1200000000"}]}`))
		default:
			http.NotFound(w, r)
		}
	}
}

func newAssistant(t *testing.T, model *fakeModel, token string, loads *[]Query) *Assistant {
	t.Helper()
	modelSrv := httptest.NewServer(model.handler(t))
	cubeSrv := httptest.NewServer(fakeCube(t, token, loads))
	t.Cleanup(modelSrv.Close)
	t.Cleanup(cubeSrv.Close)
	return &Assistant{
		Model: &Gemini{APIKey: "k-test", Model: "m-test", Endpoint: modelSrv.URL},
		Cube:  &Cube{BaseURL: cubeSrv.URL},
		Now:   func() time.Time { return time.Date(2026, 9, 22, 9, 0, 0, 0, time.UTC) },
	}
}

func TestAnswerRunsTheQueryWithThePersonsToken(t *testing.T) {
	model := &fakeModel{script: []string{callsQuery, answers}}
	var loads []Query
	a := newAssistant(t, model, "tok-alice", &loads)

	collected := time.Date(2026, 9, 22, 4, 41, 0, 0, time.UTC)
	reply, err := a.Answer(context.Background(), Request{Token: "tok-alice", Message: "doanh thu tháng trước?", DataUpdatedAt: &collected})
	if err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if reply.Answer != "Doanh thu tháng trước là 1,2 tỷ." {
		t.Errorf("answer %q", reply.Answer)
	}

	// The query reached the semantic layer once to be told to wait and once
	// to be answered, both times as the model wrote it plus the settled
	// parts: a default limit, the one-element range as a string, the order
	// as pairs.
	if len(loads) != 2 {
		t.Fatalf("%d loads, want 2 (one Continue wait)", len(loads))
	}
	q := loads[1]
	if string(q["limit"]) != "100" {
		t.Errorf("limit %s, want the default 100", q["limit"])
	}
	if !strings.Contains(string(q["timeDimensions"]), `"dateRange":"last month"`) {
		t.Errorf("dateRange not unwrapped to a string: %s", q["timeDimensions"])
	}
	if string(q["order"]) != `[["Sales.net_revenue","desc"]]` {
		t.Errorf("order %s, want pairs", q["order"])
	}
	if len(reply.Queries) != 1 || reply.Queries[0].RowCount != 1 || reply.Queries[0].Error != "" {
		t.Errorf("queries %+v", reply.Queries)
	}

	// Two turns to the model: the question, then the question plus its
	// own steps and the function result.
	if len(model.requests) != 2 {
		t.Fatalf("%d model turns, want 2", len(model.requests))
	}
	first := model.requests[0]
	if string(first["store"]) != "false" {
		t.Errorf("store %s: the conversation must not be kept on the model service", first["store"])
	}
	var system string
	_ = json.Unmarshal(first["system_instruction"], &system)
	for _, want := range []string{"run_query", "## Sales", "`Sales.net_revenue` (number): Revenue on every line.", "Joins: Customers", "Today is 2026-09-22", "last collected at 2026-09-22T04:41:00Z"} {
		if !strings.Contains(system, want) {
			t.Errorf("system instruction lacks %q", want)
		}
	}
	if strings.Contains(system, "invoice_line_id") {
		t.Errorf("system instruction names a member that is not public")
	}
	if !strings.Contains(string(first["tools"]), `"name":"run_query"`) {
		t.Errorf("tools: %s", first["tools"])
	}

	var second []Step
	if err := json.Unmarshal(model.requests[1]["input"], &second); err != nil {
		t.Fatalf("second input: %v", err)
	}
	types := make([]string, 0, len(second))
	for _, s := range second {
		types = append(types, s.Type)
	}
	if got := strings.Join(types, " "); got != "user_input thought function_call function_result" {
		t.Errorf("second turn's input: %s", got)
	}
	if second[1].Signature != "sig-1" {
		t.Errorf("thought signature not sent back: %+v", second[1])
	}
	if string(second[1].Extra["novel"]) != `{"kept":true}` {
		t.Errorf("a field this code does not know was not sent back: %+v", second[1])
	}
	if second[3].CallID != "call_1" || !strings.Contains(second[3].Result[0].Text, `"rowCount":1`) {
		t.Errorf("function result: %+v", second[3])
	}

	// The history the interface gets back is the whole exchange, ready to
	// send with the next question.
	if len(reply.History) != 6 {
		t.Errorf("history has %d steps, want 6", len(reply.History))
	}
	if reply.History[len(reply.History)-1].Text() != reply.Answer {
		t.Errorf("history does not end with the answer")
	}
}

func TestARefusedQueryGoesBackToTheModel(t *testing.T) {
	refused := strings.Replace(callsQuery, "Sales.net_revenue", "Refused.sum", 1)
	model := &fakeModel{script: []string{refused, answers}}
	var loads []Query
	a := newAssistant(t, model, "tok", &loads)

	reply, err := a.Answer(context.Background(), Request{Token: "tok", Message: "?"})
	if err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if len(reply.Queries) != 1 || !strings.Contains(reply.Queries[0].Error, "cannot be summed") {
		t.Errorf("queries %+v", reply.Queries)
	}
	var second []Step
	_ = json.Unmarshal(model.requests[1]["input"], &second)
	if !strings.Contains(second[3].Result[0].Text, "cannot be summed") {
		t.Errorf("the model was not told why: %+v", second[3])
	}
}

func TestARefusedTokenIsAnError(t *testing.T) {
	model := &fakeModel{script: []string{callsQuery, answers, callsQuery, answers}}
	var loads []Query
	a := newAssistant(t, model, "tok-real", &loads)

	// The first question reads the meta with a good token; the second finds
	// it cached and is refused at the query, which is not the model's to
	// fix.
	if _, err := a.Answer(context.Background(), Request{Token: "tok-real", Message: "?"}); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	_, err := a.Answer(context.Background(), Request{Token: "tok-forged", Message: "?"})
	if err == nil || !strings.Contains(err.Error(), "refused the token") {
		t.Errorf("err %v, want the refusal", err)
	}
}

func TestModelServiceErrorsSurface(t *testing.T) {
	model := &fakeModel{}
	var loads []Query
	a := newAssistant(t, model, "tok", &loads)

	_, err := a.Answer(context.Background(), Request{Token: "tok", Message: "?"})
	var se *ServiceError
	if !errors.As(err, &se) || se.Status != http.StatusInternalServerError {
		t.Errorf("err %v, want a service error", err)
	}
}

func TestTheModelMayNotQueryForever(t *testing.T) {
	script := make([]string, maxRounds+1)
	for i := range script {
		script[i] = callsQuery
	}
	// The closing turn answers; had it called again there would be nothing
	// to run it with.
	script[maxRounds] = answers
	model := &fakeModel{script: script}
	var loads []Query
	a := newAssistant(t, model, "tok", &loads)

	reply, err := a.Answer(context.Background(), Request{Token: "tok", Message: "?"})
	if err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if len(model.requests) != maxRounds+1 {
		t.Fatalf("%d turns, want %d queries and a closing turn", len(model.requests), maxRounds+1)
	}
	closing := model.requests[maxRounds]
	if _, declared := closing["tools"]; declared {
		t.Errorf("the closing turn still offers the function")
	}
	var input []Step
	_ = json.Unmarshal(closing["input"], &input)
	if last := input[len(input)-1]; last.Type != "user_input" || !strings.Contains(string(last.Content), "no more queries") {
		t.Errorf("the closing turn does not tell the model to answer: %+v", last)
	}
	if reply.Answer == "" || len(reply.Queries) != maxRounds {
		t.Errorf("reply %+v", reply)
	}
}

func TestParseQuery(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want map[string]string
		err  string
	}{
		{"default limit", `{"measures":["Sales.net_revenue"]}`, map[string]string{"limit": "100"}, ""},
		{"limit capped", `{"limit":10000}`, map[string]string{"limit": "500"}, ""},
		{"limit kept", `{"limit":7}`, map[string]string{"limit": "7"}, ""},
		{"limit zero", `{"limit":0}`, nil, "positive"},
		{"two-date range kept", `{"timeDimensions":[{"dimension":"Sales.revenue_date","dateRange":["2026-01-01","2026-01-31"]}]}`,
			map[string]string{"timeDimensions": `[{"dateRange":["2026-01-01","2026-01-31"],"dimension":"Sales.revenue_date"}]`}, ""},
		{"bad order", `{"order":[{"member":"Sales.net_revenue","direction":"down"}]}`, nil, "asc or desc"},
		{"not an object", `[1]`, nil, "not a query"},
		{"null", `null`, nil, "not a query"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, err := parseQuery(json.RawMessage(tc.in))
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseQuery: %v", err)
			}
			for k, v := range tc.want {
				if string(q[k]) != v {
					t.Errorf("%s = %s, want %s", k, q[k], v)
				}
			}
		})
	}
}

func TestTrimHistoryCutsAtAQuestion(t *testing.T) {
	var history []Step
	for i := 0; i < maxHistoryTurns+3; i++ {
		history = append(history, UserStep("q"), Step{Type: "thought", Signature: "s"}, Step{Type: "model_output"})
	}
	got := trimHistory(history)
	if got[0].Type != "user_input" {
		t.Errorf("trimmed history starts with %s", got[0].Type)
	}
	turns := 0
	for _, s := range got {
		if s.Type == "user_input" {
			turns++
		}
	}
	if turns != maxHistoryTurns {
		t.Errorf("%d turns kept, want %d", turns, maxHistoryTurns)
	}
	if len(trimHistory(nil)) != 0 {
		t.Errorf("nil history became something")
	}
}

func TestStepRoundTripsUnknownFields(t *testing.T) {
	in := `{"type":"thought","signature":"abc","summary":[{"type":"text","text":"…"}],"x":1}`
	var s Step
	if err := json.Unmarshal([]byte(in), &s); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var a, b map[string]any
	_ = json.Unmarshal([]byte(in), &a)
	_ = json.Unmarshal(out, &b)
	if len(a) != len(b) || b["x"] != float64(1) || b["signature"] != "abc" {
		t.Errorf("round trip lost something: %s", out)
	}
}

func TestConfigureSetsTheModelTheRulesAndTheStyle(t *testing.T) {
	model := &fakeModel{script: []string{answers}}
	var loads []Query
	a := newAssistant(t, model, "tok", &loads)
	a.Model.APIKey = "k-wired"
	a.Configure = func(ctx context.Context) (Config, error) {
		return Config{Enabled: true, APIKey: "k-test", Model: "m-saved", Rules: "Say tỷ, never triệu.", Voice: "Puck", SpeechModel: "tts"}, nil
	}

	_, err := a.Answer(context.Background(), Request{Token: "tok", Message: "?", Style: Style{Language: "vi", Length: "short", Revenue: "shipped"}})
	if err != nil {
		t.Fatalf("Answer: %v", err)
	}
	req := model.requests[0]
	if string(req["model"]) != `"m-saved"` {
		t.Errorf("model %s, want the configured one", req["model"])
	}
	var system string
	_ = json.Unmarshal(req["system_instruction"], &system)
	for _, want := range []string{"# Guidance from this deployment's administrator", "Say tỷ, never triệu.", "# This person's preferences", "Answer in Vietnamese", "Be as short", "shipped revenue (Sales.net_revenue)"} {
		if !strings.Contains(system, want) {
			t.Errorf("system instruction lacks %q", want)
		}
	}

	// A configuration that says no is a refusal, not a fall-back to the
	// wired model.
	a.Configure = func(ctx context.Context) (Config, error) { return Config{Enabled: false, APIKey: "k"}, nil }
	if _, err := a.Answer(context.Background(), Request{Token: "tok", Message: "?"}); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Errorf("err %v", err)
	}
}

func TestStyleAndConfigValidation(t *testing.T) {
	if err := (Style{}).Validate(); err != nil {
		t.Errorf("empty style: %v", err)
	}
	if err := (Style{Language: "fr"}).Validate(); err == nil {
		t.Errorf("unknown language accepted")
	}
	if (Style{}).instruction() != "" {
		t.Errorf("an empty style adds to the instruction")
	}
	good := Config{Enabled: true, Model: "gemini-3.8-flash", Voice: "Kore", SpeechModel: DefaultSpeechModel, Suggestions: []string{"a"}}
	if err := good.Validate(); err != nil {
		t.Errorf("good config: %v", err)
	}
	if !ValidVoice("") || !ValidVoice("Sulafat") || ValidVoice("kore") {
		t.Errorf("voice names")
	}
}
