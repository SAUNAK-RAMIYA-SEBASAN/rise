package mermaid

import (
	"html"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
)

// TestUnmark compares with goldmark, which knows the rules for emphasis.
func TestUnmark(t *testing.T) {
	tags := regexp.MustCompile(`</?(p|em|strong)>`)
	parts := []string{"*", "*", "**", "_", "__", "***", "a", "b", "é", "你", " ", " ", ",", "(", ")", "\\", "\\"}
	for seed := range uint64(20000) {
		r := rand.New(rand.NewPCG(seed, 5))
		src := "x"
		for range 1 + r.IntN(14) {
			src += parts[r.IntN(len(parts))]
		}
		src += "x"
		var out strings.Builder
		if err := goldmark.Convert([]byte(src), &out); err != nil {
			t.Fatal(err)
		}
		want := html.UnescapeString(tags.ReplaceAllString(strings.TrimSpace(out.String()), ""))
		if got := unmark(src); got != want {
			t.Fatalf("seed %d, %q: got %q, want %q", seed, src, got, want)
		}
	}
}
