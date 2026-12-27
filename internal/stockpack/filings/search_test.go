package filings

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplit(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"empty":      "",
		"short":      "One line.",
		"exact":      strings.Repeat("x", passageSize),
		"lines":      strings.Repeat("A short line.\n", 500),
		"one line":   strings.Repeat("word ", 2000),
		"no spaces":  "x" + strings.Repeat("€", passageSize),
		"long first": strings.Repeat("word ", 400) + "\nnext",
	} {
		parts := split(text)
		for _, p := range parts {
			if p == "" || len(p) > passageSize || !utf8.ValidString(p) {
				t.Errorf("%s: bad part of %d bytes", name, len(p))
			}
		}
		// Nothing is lost, and words stay whole.
		if name == "no spaces" {
			if strings.Join(parts, "") != text {
				t.Errorf("%s: text was lost", name)
			}
		} else if !reflect.DeepEqual(strings.Fields(strings.Join(parts, " ")), strings.Fields(text)) {
			t.Errorf("%s: words were lost or cut", name)
		}
		if name == "lines" && !strings.HasSuffix(parts[0], "A short line.") {
			t.Errorf("%s: cut inside a line: %q", name, parts[0])
		}
	}
}

func TestBestFindsWholeNumbers(t *testing.T) {
	t.Parallel()
	parts := []string{"Sales in 2025.", "Sales were $4.2 billion.", "It sold 4000 cars and 2 boats."}
	if picked, matches := best(parts, "4.2"); matches != 2 || !slices.Equal(picked, []int{1, 2}) {
		t.Errorf("picked %v of %d", picked, matches)
	}
}

func TestOneRareWordBeatsTwoCommonOnes(t *testing.T) {
	t.Parallel()
	parts := slices.Repeat([]string{"The cars."}, 20)
	parts[15] = "A boat."
	if picked, matches := best(parts, "the cars boat"); matches != 20 || !slices.Contains(picked, 15) {
		t.Errorf("picked %v of %d", picked, matches)
	}
}
