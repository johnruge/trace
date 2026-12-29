package passages

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxPassage   = 1000 // bytes
	smallPassage = 300  // shorter ones are joined to what follows, and so are lists
)

// span is a range of bytes in the text.
type span struct{ start, end int }

// split cuts text[start:end] into passages of at most maxPassage bytes. It keeps
// paragraphs whole if they fit, and a heading with the paragraph under it.
func split(text string, start, end int) []span {
	var out []span
	var cur span
	body := false   // cur has more than headings
	points := false // the last paragraph was a point in a list
	flush := func() {
		if cur.end > cur.start {
			out = append(out, cur)
		}
		cur, body = span{}, false
	}
	for start < end {
		// The next paragraph ends at a blank line.
		p := span{start, end}
		if i := strings.Index(text[start:end], "\n\n"); i >= 0 {
			p.end = start + i
		}
		start = p.end + 2
		if p = trim(text, p); p.start == p.end {
			continue
		}
		if isFurniture(text[p.start:p.end]) {
			if body {
				flush()
			}
			continue
		}
		heading := isHeading(text[p.start:p.end])
		// The points of a list belong together: revenue without the profit under it
		// is half an answer.
		list := isPoint(text[p.start:p.end]) && (points || strings.HasSuffix(text[cur.start:cur.end], ":"))
		points = isPoint(text[p.start:p.end])
		if cur.end > cur.start && (cur.end-cur.start < smallPassage || list) && !(heading && body) &&
			(p.end-cur.start <= maxPassage || !body) {
			cur.end = p.end
		} else {
			flush()
			cur = p
		}
		body = body || !heading
		for cur.end-cur.start > maxPassage {
			at := cut(text[cur.start : cur.start+maxPassage+1])
			rest := trim(text, span{cur.start + at, cur.end})
			out = append(out, trim(text, span{cur.start, cur.start + at}))
			cur = rest
		}
	}
	flush()
	return out
}

func trim(text string, s span) span {
	t := strings.TrimLeftFunc(text[s.start:s.end], unicode.IsSpace)
	s.start = s.end - len(t)
	s.end = s.start + len(strings.TrimRightFunc(t, unicode.IsSpace))
	return s
}

// cut picks where to end a passage that is too long: after a line, else after a
// sentence, else between words, and never inside a character. s is one byte
// longer than a passage may be.
func cut(s string) int {
	for _, border := range []string{"\n", ". ", " "} {
		// Not in the first half, or the pieces would be tiny.
		if i := strings.LastIndex(s, border); i > len(s)/2 {
			return i + len(border) - 1
		}
	}
	end := len(s) - 1
	for i := 0; i < utf8.UTFMax && !utf8.RuneStart(s[end]); i++ {
		end--
	}
	return end
}

// furniture is what is printed on every page, such as its number and the report's
// name, and the line with a file's own name that starts an exhibit.
var furniture = regexp.MustCompile(`(?i)^(?:[-–— ]*\d{1,3}[-–— ]*|table of contents|[^\n]{0,80}\|[^\n]{0,40}form 10-[kq][^\n]{0,40}\d{1,3}|index|[a-z0-9./-]+ \d{1,2} \S+\.html? [^\n]{0,60})$`)

func isFurniture(paragraph string) bool {
	return len(paragraph) < 160 && furniture.MatchString(paragraph)
}

func isPoint(s string) bool {
	return strings.HasPrefix(s, "•") || strings.HasPrefix(s, "●") || strings.HasPrefix(s, "▪") || strings.HasPrefix(s, "◦") || strings.HasPrefix(s, "·")
}

// isHeading guesses: a short line that doesn't end like a sentence.
func isHeading(s string) bool {
	return len(s) < 150 && !isPoint(s) && !strings.Contains(s, "\n") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, ";")
}
