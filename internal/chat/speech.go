package chat

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// DefaultSpeechModel and DefaultVoice are what an answer is spoken with
// when the deployment names nothing else.
const (
	DefaultSpeechModel = "gemini-3.1-flash-tts-preview"
	DefaultVoice       = "Kore"
)

// Speech turns text into sound through the model service's speech model.
type Speech struct {
	Model *Gemini
	// SpeechModel is the speech model's name; Voice one of its voices.
	SpeechModel string
	Voice       string
}

// Audio is one piece of sound: signed 16-bit little-endian samples, one
// channel, at the sample rate given.
type Audio struct {
	PCM        []byte
	SampleRate int
}

// Say streams the sound of one piece of text to onAudio, in order, until
// the text has been spoken. The speech model reads what it is given, so
// the text is prose: markdown and code are taken out by the caller.
func (s *Speech) Say(ctx context.Context, text string, onAudio func(Audio)) error {
	model := s.SpeechModel
	if model == "" {
		model = DefaultSpeechModel
	}
	voice := s.Voice
	if voice == "" {
		voice = DefaultVoice
	}
	body, err := json.Marshal(map[string]any{
		"model":           model,
		"input":           text,
		"stream":          true,
		"response_format": map[string]string{"type": "audio"},
		"generation_config": map[string]any{
			"speech_config": []map[string]string{{"voice": voice}},
		},
	})
	if err != nil {
		return err
	}
	res, err := s.Model.post(ctx, body, true)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	return readEvents(ctx, res.Body, func(ev event) error {
		var e struct {
			Type  string          `json:"event_type"`
			Delta json.RawMessage `json:"delta"`
			Inter json.RawMessage `json:"interaction"`
		}
		if err := json.Unmarshal(ev.Data, &e); err != nil {
			return fmt.Errorf("speech: stream: decode: %w", err)
		}
		switch e.Type {
		case "step.delta":
			var d streamDelta
			if err := json.Unmarshal(e.Delta, &d); err != nil {
				return fmt.Errorf("speech: stream: delta: %w", err)
			}
			if d.Type != "audio" || d.Data == "" {
				return nil
			}
			pcm, err := base64.StdEncoding.DecodeString(d.Data)
			if err != nil {
				return fmt.Errorf("speech: stream: audio: %w", err)
			}
			rate := d.SampleRate
			if rate == 0 {
				rate = 24000
			}
			onAudio(Audio{PCM: pcm, SampleRate: rate})
		case "interaction.failed", "error":
			var in Interaction
			_ = json.Unmarshal(e.Inter, &in)
			msg := "speech failed"
			if in.Error != nil && in.Error.Message != "" {
				msg = in.Error.Message
			}
			return &ServiceError{Status: 200, Message: msg}
		}
		return nil
	})
}

// speaker says an answer as it is written: text goes in as the model
// produces it, is cut into sentences, and each sentence is spoken as soon
// as it is complete, in order, while the next is still being written.
type speaker struct {
	speech  *Speech
	onAudio func(Audio)
	ctx     context.Context

	pending strings.Builder
	// spoken counts what has been sent to be said, so that the first piece
	// can leave sooner than the rest.
	spoken  int
	queue   chan string
	closing sync.Once
	done    sync.WaitGroup
	errMu   sync.Mutex
	err     error
}

// queuedSentences is how many finished sentences may wait to be spoken. The
// model writes faster than anyone speaks, so the queue fills on a long
// answer; past this the model's turn waits for the voice, which is fine.
const queuedSentences = 32

func newSpeaker(ctx context.Context, speech *Speech, onAudio func(Audio)) *speaker {
	sp := &speaker{speech: speech, onAudio: onAudio, ctx: ctx, queue: make(chan string, queuedSentences)}
	sp.done.Add(1)
	go sp.run()
	return sp
}

func (sp *speaker) run() {
	defer sp.done.Done()
	for sentence := range sp.queue {
		if sp.failed() != nil {
			continue
		}
		if err := sp.speech.Say(sp.ctx, sentence, sp.onAudio); err != nil {
			sp.errMu.Lock()
			sp.err = err
			sp.errMu.Unlock()
		}
	}
}

func (sp *speaker) failed() error {
	sp.errMu.Lock()
	defer sp.errMu.Unlock()
	return sp.err
}

// write takes text as the model produces it and speaks every sentence
// that is complete.
func (sp *speaker) write(delta string) {
	sp.pending.WriteString(delta)
	text := sp.pending.String()
	sentences, rest := splitSentences(text, sp.least())
	sp.pending.Reset()
	sp.pending.WriteString(rest)
	for _, s := range sentences {
		sp.say(s)
	}
}

// least is how long a piece must be to be spoken on its own.
func (sp *speaker) least() int {
	if sp.spoken == 0 {
		return minFirstSentence
	}
	return minSentence
}

func (sp *speaker) say(sentence string) {
	prose := speakable(sentence)
	if prose == "" {
		return
	}
	sp.spoken++
	select {
	case sp.queue <- prose:
	case <-sp.ctx.Done():
	}
}

// flush speaks what is pending, however short: the model's turn has ended,
// so what it wrote is complete.
func (sp *speaker) flush() {
	if rest := strings.TrimSpace(sp.pending.String()); rest != "" {
		sp.say(rest)
	}
	sp.pending.Reset()
}

// close speaks what is left and waits until everything queued has been
// said. It returns the first error the speech model raised, if any: the
// text was still shown, so the answer stands and the silence is reported.
func (sp *speaker) close() error {
	sp.flush()
	sp.closing.Do(func() { close(sp.queue) })
	sp.done.Wait()
	return sp.failed()
}

// abandon stops the speaker without waiting for it, for a run that
// failed before its answer: whatever was queued is still said, and the
// goroutine ends with it.
func (sp *speaker) abandon() {
	sp.closing.Do(func() { close(sp.queue) })
}

// minSentence is the least a piece of text is spoken on its own; anything
// shorter is joined to what follows, so that a heading or a bullet's first
// words do not become a clip of their own. The first piece of an answer is
// let out shorter: the speech model takes about two seconds to answer
// whatever it is given, so the sooner the first sentence leaves, the
// sooner the person hears anything at all.
const (
	minSentence      = 24
	minFirstSentence = 10
)

// splitSentences cuts text at the ends of sentences and at line breaks,
// returning the complete sentences and the tail that is still being
// written. A stop followed by a space ends a sentence; one inside a number
// ("1.234.567") does not.
func splitSentences(text string, least int) (sentences []string, rest string) {
	start := 0
	runes := []rune(text)
	var acc strings.Builder
	emit := func(end int) {
		piece := strings.TrimSpace(string(runes[start:end]))
		start = end
		if piece == "" {
			return
		}
		if acc.Len() > 0 {
			acc.WriteString(" ")
		}
		acc.WriteString(piece)
		if acc.Len() >= least {
			sentences = append(sentences, acc.String())
			acc.Reset()
			// Only the first piece of an answer is let out short.
			least = minSentence
		}
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\n':
			emit(i + 1)
		case r == '.' || r == '!' || r == '?':
			// End of a sentence when followed by space or end of text — but
			// only when the whole text goes on, since a stop at the very end
			// of what has arrived may be a number still being written.
			if i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
				emit(i + 1)
			}
		}
	}
	rest = strings.TrimLeft(string(runes[start:]), " \t")
	if acc.Len() > 0 {
		rest = acc.String() + " " + rest
	}
	return sentences, rest
}

var (
	// A figure written to the đồng with an approximation beside it, the
	// way the assistant writes money: the voice says the approximation.
	approximated = regexp.MustCompile(`\d{1,3}(?:[.,]\d{3}){2,}(?:,\d+)?\s*(?:đ|đồng|VNĐ|VND)?\s*\(~?\s*([^)]+)\)`)
	// A figure written to the đồng on its own: the voice rounds it.
	longFigure  = regexp.MustCompile(`\d{1,3}(?:\.\d{3}){2,}`)
	codeFence   = regexp.MustCompile("(?s)```.*?```")
	inlineCode  = regexp.MustCompile("`([^`]*)`")
	markdownURL = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	markdownSym = regexp.MustCompile(`[*_#>|~]+`)
	bulletMark  = regexp.MustCompile(`(?m)^\s*(?:[-•]|\d+\.)\s+`)
	tableRule   = regexp.MustCompile(`(?m)^\s*[-:| ]+$`)
	spaces      = regexp.MustCompile(`\s+`)
)

// spokenFigure says a number written to the đồng the way a person would
// read it out: in billions or millions, to one decimal, with the
// Vietnamese comma. Anything under a million is read as it is.
func spokenFigure(digits string) string {
	var n float64
	for _, r := range digits {
		if r >= '0' && r <= '9' {
			n = n*10 + float64(r-'0')
		}
	}
	say := func(v float64, unit string) string {
		text := strconv.FormatFloat(v, 'f', 1, 64)
		text = strings.TrimSuffix(text, ".0")
		return strings.Replace(text, ".", ",", 1) + " " + unit
	}
	switch {
	case n >= 1e9:
		return say(n/1e9, "tỷ")
	case n >= 1e6:
		return say(n/1e6, "triệu")
	default:
		return digits
	}
}

// speakable is the prose of a piece of markdown: what a person would say
// reading it aloud, with the marks that are for the eye taken out and
// the long figures said short.
func speakable(md string) string {
	s := codeFence.ReplaceAllString(md, "")
	s = approximated.ReplaceAllString(s, "$1")
	s = longFigure.ReplaceAllStringFunc(s, spokenFigure)
	s = tableRule.ReplaceAllString(s, "")
	s = inlineCode.ReplaceAllString(s, "$1")
	s = markdownURL.ReplaceAllString(s, "$1")
	s = bulletMark.ReplaceAllString(s, "")
	s = markdownSym.ReplaceAllString(s, "")
	s = spaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}
