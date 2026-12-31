package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// sse writes one event block.
func sse(name, data string) string {
	return "event: " + name + "\ndata: " + data + "\n\n"
}

// A streamed turn: a thought in two signature pieces, a sentence of text
// in three pieces, and a function call whose arguments arrive in two.
const streamedTurn = `event: interaction.created
data: {"interaction":{"id":"","status":"in_progress"},"event_type":"interaction.created"}

event: step.start
data: {"index":0,"step":{"type":"thought"},"event_type":"step.start"}

event: step.delta
data: {"index":0,"delta":{"signature":"sig-","type":"thought_signature"},"event_type":"step.delta"}

event: step.delta
data: {"index":0,"delta":{"signature":"1","type":"thought_signature"},"event_type":"step.delta"}

event: step.stop
data: {"index":0,"event_type":"step.stop"}

event: step.start
data: {"index":1,"step":{"type":"model_output"},"event_type":"step.start"}

event: step.delta
data: {"index":1,"delta":{"text":"Doanh thu ","type":"text"},"event_type":"step.delta"}

: keep-alive

event: step.delta
data: {"index":1,"delta":{"text":"tháng 8 là ","type":"text"},"event_type":"step.delta"}

event: step.delta
data: {"index":1,"delta":{"text":"412,3 tỷ.","type":"text"},"event_type":"step.delta"}

event: step.stop
data: {"index":1,"event_type":"step.stop"}

event: step.start
data: {"index":2,"step":{"id":"call_1","type":"function_call","name":"run_query","arguments":{}},"event_type":"step.start"}

event: step.delta
data: {"index":2,"delta":{"arguments":"{\"measures\":[\"Sales.net_re","type":"arguments_delta"},"event_type":"step.delta"}

event: step.delta
data: {"index":2,"delta":{"arguments":"venue\"]}","type":"arguments_delta"},"event_type":"step.delta"}

event: step.stop
data: {"index":2,"event_type":"step.stop"}

event: interaction.completed
data: {"interaction":{"id":"","status":"requires_action","usage":{"total_tokens":42}},"event_type":"interaction.completed"}

event: done
data: [DONE]

`

func TestStreamReassemblesTheTurn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("alt") != "sse" {
			t.Errorf("stream not asked as sse: %s", r.URL)
		}
		var body map[string]json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		if string(body["stream"]) != "true" || string(body["store"]) != "false" {
			t.Errorf("body: stream %s store %s", body["stream"], body["store"])
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(streamedTurn))
	}))
	defer srv.Close()

	g := &Gemini{APIKey: "k", Model: "m", Endpoint: srv.URL}
	var deltas []string
	in, err := g.Stream(context.Background(), Turn{Input: []Step{UserStep("?")}}, func(d string) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if got := strings.Join(deltas, "|"); got != "Doanh thu |tháng 8 là |412,3 tỷ." {
		t.Errorf("text deltas: %s", got)
	}
	if in.Status != "requires_action" || in.Usage.TotalTokens != 42 {
		t.Errorf("interaction: %+v", in)
	}
	if len(in.Steps) != 3 {
		t.Fatalf("%d steps", len(in.Steps))
	}
	if in.Steps[0].Type != "thought" || in.Steps[0].Signature != "sig-1" {
		t.Errorf("thought: %+v", in.Steps[0])
	}
	if in.Text() != "Doanh thu tháng 8 là 412,3 tỷ." {
		t.Errorf("text: %q", in.Text())
	}
	calls := in.Calls()
	if len(calls) != 1 || calls[0].ID != "call_1" || string(calls[0].Arguments) != `{"measures":["Sales.net_revenue"]}` {
		t.Errorf("calls: %+v", calls)
	}
	// What goes back next turn is the same shape a whole response gives.
	out, _ := json.Marshal(in.Steps[0])
	if string(out) != `{"type":"thought","signature":"sig-1"}` {
		t.Errorf("thought step as sent back: %s", out)
	}
}

func TestStreamReportsARefusedRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"API key not valid"}}`, http.StatusBadRequest)
	}))
	defer srv.Close()
	g := &Gemini{APIKey: "k", Model: "m", Endpoint: srv.URL}
	_, err := g.Stream(context.Background(), Turn{}, nil)
	se, ok := err.(*ServiceError)
	if !ok || se.Status != 400 || !strings.Contains(se.Message, "not valid") {
		t.Errorf("err %v", err)
	}
}

func TestSplitSentences(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
		rest string
	}{
		{"Doanh thu tháng 8 là 412,3 tỷ. Tăng 6,1% so với tháng 7. Phần còn", []string{"Doanh thu tháng 8 là 412,3 tỷ.", "Tăng 6,1% so với tháng 7."}, "Phần còn"},
		// A stop inside a number, and one at the very end, do not cut.
		{"Tổng là 1.234.567 đ.", nil, "Tổng là 1.234.567 đ."},
		// A line break cuts; a short line waits for the next; a colon
		// before a figure does not cut.
		{"## Kết quả\n- Doanh thu thuần: 268,5 tỷ\n- Giá vốn: 232,4 tỷ\n", []string{"## Kết quả - Doanh thu thuần: 268,5 tỷ", "- Giá vốn: 232,4 tỷ"}, ""},
		{"## Kết quả\n- Giá\n", nil, "## Kết quả - Giá "},
		{"", nil, ""},
	} {
		got, rest := splitSentences(tc.in, minSentence)
		if strings.Join(got, "|") != strings.Join(tc.want, "|") || rest != tc.rest {
			t.Errorf("%q: got %q rest %q, want %q rest %q", tc.in, got, rest, tc.want, tc.rest)
		}
	}
}

func TestSpeakable(t *testing.T) {
	for _, tc := range []struct{ md, want string }{
		{"**Doanh thu** ghi nhận (`GeneralLedger`) tháng 8 là **412,3 tỷ**.\n\n- Xuất khẩu: 185 tỷ\n1. Nội địa\n| a | b |\n|---|---|\n```json\n{\"x\":1}\n```\n[chi tiết](http://x)",
			"Doanh thu ghi nhận (GeneralLedger) tháng 8 là 412,3 tỷ. Xuất khẩu: 185 tỷ Nội địa a b chi tiết"},
		// Money to the đồng is said as its approximation when one is given,
		// and rounded when not.
		{"B01: 123.456.789.012 đ (~123,46 tỷ đ); B02: 654.321.000 đ (~654,32 triệu đ).", "B01: 123,46 tỷ đ; B02: 654,32 triệu đ."},
		{"Tổng cộng 345.678.901.234 đồng, trong đó 5.812.345 đ khác và 12.345 đ lẻ.", "Tổng cộng 345,7 tỷ đồng, trong đó 5,8 triệu đ khác và 12.345 đ lẻ."},
	} {
		if got := speakable(tc.md); got != tc.want {
			t.Errorf("got  %q\nwant %q", got, tc.want)
		}
	}
}

// fakeSpeech plays the speech model: each request is answered with two
// audio chunks whose bytes spell the text, so the order can be checked.
func fakeSpeech(t *testing.T, seen *[]string, mu *sync.Mutex) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model  string `json:"model"`
			Input  string `json:"input"`
			Stream bool   `json:"stream"`
			Format struct {
				Type string `json:"type"`
			} `json:"response_format"`
			Gen struct {
				Speech []struct {
					Voice string `json:"voice"`
				} `json:"speech_config"`
			} `json:"generation_config"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if !body.Stream || body.Format.Type != "audio" || len(body.Gen.Speech) != 1 || body.Gen.Speech[0].Voice != "Kore" || body.Model != DefaultSpeechModel {
			t.Errorf("speech request: %+v", body)
		}
		mu.Lock()
		*seen = append(*seen, body.Input)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		half := len(body.Input) / 2
		for _, piece := range []string{body.Input[:half], body.Input[half:]} {
			data, _ := json.Marshal(map[string]any{"index": 0, "event_type": "step.delta", "delta": map[string]any{
				"type": "audio", "mime_type": "audio/l16", "sample_rate": 24000, "data": base64.StdEncoding.EncodeToString([]byte(piece)),
			}})
			_, _ = w.Write([]byte(sse("step.delta", string(data))))
		}
		_, _ = w.Write([]byte(sse("done", "[DONE]")))
	}
}

func TestSpeakerSaysSentencesInOrderAsTheyComplete(t *testing.T) {
	var seen []string
	var mu sync.Mutex
	srv := httptest.NewServer(fakeSpeech(t, &seen, &mu))
	defer srv.Close()
	speech := &Speech{Model: &Gemini{APIKey: "k", Endpoint: srv.URL}}

	var heard []byte
	sp := newSpeaker(context.Background(), speech, func(a Audio) {
		if a.SampleRate != 24000 {
			t.Errorf("rate %d", a.SampleRate)
		}
		heard = append(heard, a.PCM...)
	})
	for _, delta := range []string{"**Doanh thu** tháng 8 là 412,3 tỷ. Tăng ", "6,1% so với tháng 7.", " Phần bán nội bộ", " không tính."} {
		sp.write(delta)
	}
	if err := sp.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"Doanh thu tháng 8 là 412,3 tỷ.", "Tăng 6,1% so với tháng 7.", "Phần bán nội bộ không tính."}
	if strings.Join(seen, "|") != strings.Join(want, "|") {
		t.Errorf("spoken: %q", seen)
	}
	if string(heard) != strings.Join(want, "") {
		t.Errorf("heard: %q", heard)
	}
}

func TestSpeakerReportsASilentModelWithoutStoppingTheAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"quota"}}`, http.StatusTooManyRequests)
	}))
	defer srv.Close()
	speech := &Speech{Model: &Gemini{APIKey: "k", Endpoint: srv.URL}}
	sp := newSpeaker(context.Background(), speech, func(Audio) { t.Errorf("audio from a failing model") })
	sp.write("Một câu đủ dài để được nói ra. ")
	err := sp.close()
	if err == nil || !strings.Contains(err.Error(), "quota") {
		t.Errorf("err %v", err)
	}
}

func TestStreamAnswersWithTextQueriesAndVoice(t *testing.T) {
	// The model: a turn that calls the query, then a turn that answers in
	// pieces — both streamed.
	answersStreamed := strings.NewReplacer(
		`{"index":2,"step":{"id":"call_1","type":"function_call","name":"run_query","arguments":{}},"event_type":"step.start"}`, `{"index":2,"step":{"type":"thought"},"event_type":"step.start"}`,
		`"requires_action"`, `"completed"`,
	).Replace(streamedTurn)
	var turns int
	var mu sync.Mutex
	var spoken []string
	modelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var body map[string]json.RawMessage
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(string(body["model"]), "tts") {
			fakeSpeech(t, &spoken, &mu).ServeHTTP(w, r)
			return
		}
		mu.Lock()
		turns++
		n := turns
		mu.Unlock()
		if n == 1 {
			_, _ = w.Write([]byte(streamedTurn))
		} else {
			_, _ = w.Write([]byte(answersStreamed))
		}
	}))
	defer modelSrv.Close()
	var loads []Query
	cubeSrv := httptest.NewServer(fakeCube(t, "tok", &loads))
	defer cubeSrv.Close()
	model := &Gemini{APIKey: "k", Model: "m", Endpoint: modelSrv.URL}
	a := &Assistant{
		Model:  model,
		Cube:   &Cube{BaseURL: cubeSrv.URL},
		Speech: &Speech{Model: &Gemini{APIKey: "k", Model: "tts", Endpoint: modelSrv.URL}},
		Now:    func() time.Time { return time.Date(2026, 9, 22, 9, 0, 0, 0, time.UTC) },
	}

	l := &recordingListener{}
	reply, err := a.Stream(context.Background(), Request{Token: "tok", Message: "?", Voice: "Kore"}, l)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if reply.Answer != "Doanh thu tháng 8 là 412,3 tỷ." || len(reply.Queries) != 1 || reply.Queries[0].RowCount != 1 {
		t.Errorf("reply: %+v", reply)
	}
	// Text from both turns reached the listener as it came; the query as it
	// ran; the sound of every sentence, in order, before the reply.
	if got := strings.Join(l.text, ""); got != "Doanh thu tháng 8 là 412,3 tỷ.Doanh thu tháng 8 là 412,3 tỷ." {
		t.Errorf("text: %q", got)
	}
	if len(l.queries) != 1 {
		t.Errorf("queries: %+v", l.queries)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(spoken, "|") != "Doanh thu tháng 8 là 412,3 tỷ.|Doanh thu tháng 8 là 412,3 tỷ." {
		t.Errorf("spoken: %q", spoken)
	}
	if string(l.audio) != "Doanh thu tháng 8 là 412,3 tỷ.Doanh thu tháng 8 là 412,3 tỷ." {
		t.Errorf("audio: %q", l.audio)
	}
	// The history has the streamed steps as they would have come whole.
	if len(reply.History) != 8 {
		t.Errorf("history has %d steps", len(reply.History))
	}
	if l.replied == nil || l.replied.Answer != reply.Answer {
		t.Errorf("the reply was not announced to the listener")
	}
}

func TestStreamWithoutVoiceSpeaksNothing(t *testing.T) {
	modelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		if strings.Contains(string(body["model"]), "tts") {
			t.Errorf("the speech model was asked without a voice being wanted")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(strings.NewReplacer(
			`{"index":2,"step":{"id":"call_1","type":"function_call","name":"run_query","arguments":{}},"event_type":"step.start"}`, `{"index":2,"step":{"type":"thought"},"event_type":"step.start"}`,
			`"requires_action"`, `"completed"`,
		).Replace(streamedTurn)))
	}))
	defer modelSrv.Close()
	var loads []Query
	cubeSrv := httptest.NewServer(fakeCube(t, "tok", &loads))
	defer cubeSrv.Close()
	model := &Gemini{APIKey: "k", Model: "m", Endpoint: modelSrv.URL}
	a := &Assistant{Model: model, Cube: &Cube{BaseURL: cubeSrv.URL}, Speech: &Speech{Model: &Gemini{APIKey: "k", Model: "tts", Endpoint: modelSrv.URL}}}
	l := &recordingListener{}
	if _, err := a.Stream(context.Background(), Request{Token: "tok", Message: "?"}, l); err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if len(l.audio) != 0 {
		t.Errorf("audio without a voice asked for")
	}
}

type recordingListener struct {
	text    []string
	queries []RanQuery
	audio   []byte
	replied *Reply
}

func (l *recordingListener) Text(d string)     { l.text = append(l.text, d) }
func (l *recordingListener) Query(q RanQuery)  { l.queries = append(l.queries, q) }
func (l *recordingListener) Answered(r *Reply) { l.replied = r }
func (l *recordingListener) Audio(a Audio)     { l.audio = append(l.audio, a.PCM...) }

func TestTheFirstPieceOfAnAnswerIsSpokenSooner(t *testing.T) {
	var seen []string
	var mu sync.Mutex
	srv := httptest.NewServer(fakeSpeech(t, &seen, &mu))
	defer srv.Close()
	sp := newSpeaker(context.Background(), &Speech{Model: &Gemini{APIKey: "k", Endpoint: srv.URL}}, func(Audio) {})

	// An opening line too short to be a sentence of its own later on goes
	// out at once, because until something has been said there is silence.
	sp.write("Tôi sẽ tra cứu. ")
	sp.write("Doanh thu ghi nhận tháng 8 là 412,3 tỷ. Ngắn.")
	if err := sp.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	// The last piece is short but is said anyway: the answer has ended and
	// nothing follows to join it to.
	want := []string{"Tôi sẽ tra cứu.", "Doanh thu ghi nhận tháng 8 là 412,3 tỷ.", "Ngắn."}
	if strings.Join(seen, "|") != strings.Join(want, "|") {
		t.Errorf("spoken %q, want %q", seen, want)
	}
}
