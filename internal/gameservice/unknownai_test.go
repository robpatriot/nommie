package gameservice_test

import (
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/gameservice"
)

// A label is the client's text, up to the size of a request, and the error's
// text reaches the log: it quotes no more than the label's first 32 bytes.
func TestUnknownAIErrorQuotesAtMostTheLabelsStart(t *testing.T) {
	start := strings.Repeat("a", 32)
	err := gameservice.UnknownAIError{Personality: start + strings.Repeat("b", 10_000), Difficulty: "strong"}
	text := err.Error()
	if !strings.Contains(text, start) || strings.Contains(text, "b") {
		t.Fatalf("the text %q should quote the label's first 32 bytes and nothing after them", text)
	}

	short := gameservice.UnknownAIError{Personality: "zed", Difficulty: "weak"}.Error()
	if !strings.Contains(short, `"zed"`) || !strings.Contains(short, `"weak"`) {
		t.Fatalf("the text %q should quote a short label and the difficulty whole", short)
	}
}
