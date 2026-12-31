package chat

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Config is how one deployment's assistant is set up. The environment
// file gives the defaults; what an administrator saves overrides them, so
// that a deployment can be configured from the interface without a
// restart, and one without an administrator still runs from its file.
type Config struct {
	// Enabled is whether the assistant is offered at all. With no key it
	// cannot be, whatever this says.
	Enabled bool `json:"enabled"`
	// APIKey is the model service's key. Never sent to the browser.
	APIKey string `json:"apiKey,omitempty"`
	Model  string `json:"model"`
	// Voice is one of the speech model's voices, or empty for none.
	Voice       string `json:"voice"`
	SpeechModel string `json:"speechModel"`
	// Rules is guidance the administrator adds to the assistant's
	// instruction: what the figures mean here, what to say and not say.
	// It is added to the rules built in, never in their place.
	Rules string `json:"rules"`
	// Suggestions are the questions the interface offers before the first
	// one is asked.
	Suggestions []string `json:"suggestions"`
}

// Available reports whether the assistant can answer at all.
func (c Config) Available() bool {
	return c.Enabled && c.APIKey != ""
}

// Voices are the speech model's voices, by name, each with the one word
// the model service uses to describe it.
var Voices = []struct {
	Name  string `json:"name"`
	Style string `json:"style"`
}{
	{"Zephyr", "Bright"}, {"Puck", "Upbeat"}, {"Charon", "Informative"}, {"Kore", "Firm"},
	{"Fenrir", "Excitable"}, {"Leda", "Youthful"}, {"Orus", "Firm"}, {"Aoede", "Breezy"},
	{"Callirrhoe", "Easy-going"}, {"Autonoe", "Bright"}, {"Enceladus", "Breathy"}, {"Iapetus", "Clear"},
	{"Umbriel", "Easy-going"}, {"Algieba", "Smooth"}, {"Despina", "Smooth"}, {"Erinome", "Clear"},
	{"Algenib", "Gravelly"}, {"Rasalgethi", "Informative"}, {"Laomedeia", "Upbeat"}, {"Achernar", "Soft"},
	{"Alnilam", "Firm"}, {"Schedar", "Even"}, {"Gacrux", "Mature"}, {"Pulcherrima", "Forward"},
	{"Achird", "Friendly"}, {"Zubenelgenubi", "Casual"}, {"Vindemiatrix", "Gentle"}, {"Sadachbia", "Lively"},
	{"Sadaltager", "Knowledgeable"}, {"Sulafat", "Warm"},
}

// ValidVoice reports whether a name is one of the voices. The empty name
// is valid and means no voice.
func ValidVoice(name string) bool {
	if name == "" {
		return true
	}
	for _, v := range Voices {
		if v.Name == name {
			return true
		}
	}
	return false
}

// Models the interface offers for the assistant and for its voice. Any
// other name the model service knows may be typed in; these are the ones
// worth offering.
var (
	Models       = []string{"gemini-3.8-flash", "gemini-3.7-flash", "gemini-3.6-flash", "gemini-3.5-flash", "gemini-3.5-flash-lite", "gemini-3.1-pro-preview"}
	SpeechModels = []string{"gemini-3.1-flash-tts-preview", "gemini-2.5-flash-preview-tts", "gemini-2.5-pro-preview-tts"}
)

const (
	maxRules          = 16 << 10
	maxSuggestions    = 8
	maxSuggestionSize = 200
)

// Validate checks what an administrator saved. The key is not checked
// here — only the model service can — and an empty one is allowed, since
// it means "the one in the environment".
func (c Config) Validate() error {
	if strings.TrimSpace(c.Model) == "" {
		return errors.New("model is empty")
	}
	if strings.ContainsAny(c.Model, " \t\n/") || strings.ContainsAny(c.SpeechModel, " \t\n/") {
		return errors.New("a model name has no spaces or slashes")
	}
	if !ValidVoice(c.Voice) {
		return fmt.Errorf("voice %q is not one of the voices", c.Voice)
	}
	if c.Voice != "" && strings.TrimSpace(c.SpeechModel) == "" {
		return errors.New("a voice needs a speech model")
	}
	if len(c.Rules) > maxRules {
		return fmt.Errorf("rules are %d bytes, at most %d", len(c.Rules), maxRules)
	}
	if !utf8.ValidString(c.Rules) {
		return errors.New("rules are not valid text")
	}
	if len(c.Suggestions) > maxSuggestions {
		return fmt.Errorf("%d suggestions, at most %d", len(c.Suggestions), maxSuggestions)
	}
	for _, s := range c.Suggestions {
		if strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > maxSuggestionSize {
			return fmt.Errorf("a suggestion is empty or longer than %d characters", maxSuggestionSize)
		}
	}
	return nil
}

// Style is how one person wants their answers: kept by the interface with
// the account's preferences and sent with each question, so the api holds
// nothing per person.
type Style struct {
	// Language: "" follows the question; else a language name the model is
	// told to answer in ("vi", "en").
	Language string `json:"language,omitempty"`
	// Length: "" or "full" for the usual answer, "short" for the figure
	// and one line.
	Length string `json:"length,omitempty"`
	// Revenue: "" or "recognised" for the books, "shipped" for the sales
	// documents, when a question says just "revenue".
	Revenue string `json:"revenue,omitempty"`
}

// Validate refuses values the instruction has no words for.
func (s Style) Validate() error {
	switch s.Language {
	case "", "vi", "en":
	default:
		return fmt.Errorf("language %q", s.Language)
	}
	switch s.Length {
	case "", "full", "short":
	default:
		return fmt.Errorf("length %q", s.Length)
	}
	switch s.Revenue {
	case "", "recognised", "shipped":
	default:
		return fmt.Errorf("revenue %q", s.Revenue)
	}
	return nil
}

// instruction is what the style adds to the assistant's instruction, or
// nothing when the person has kept every default.
func (s Style) instruction() string {
	var lines []string
	switch s.Language {
	case "vi":
		lines = append(lines, "Answer in Vietnamese, whatever language the question is in.")
	case "en":
		lines = append(lines, "Answer in English, whatever language the question is in.")
	}
	if s.Length == "short" {
		lines = append(lines, "Be as short as the answer allows: the figure, its period and scope, one line of context at most. No lists unless the question asks for a breakdown.")
	}
	switch s.Revenue {
	case "recognised":
		lines = append(lines, "When a question says just \"revenue\", give recognised revenue (GeneralLedger.net_revenue) and do not mention shipped revenue unless asked.")
	case "shipped":
		lines = append(lines, "When a question says just \"revenue\", give shipped revenue (Sales.net_revenue) and say that it is shipped, not recognised, revenue.")
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n# This person's preferences\n\n- " + strings.Join(lines, "\n- ") + "\n"
}
