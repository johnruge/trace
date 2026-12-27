package passages

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// section is a part of the text under one heading. Its range leaves out the
// heading, whose words ("Departure of Directors") say nothing about the filing.
type section struct {
	keys []string // "5.02", "1A", or for a 10-Q "II-1A"; none if unknown
	span
}

var (
	item8K = regexp.MustCompile(`(?i)^(?:section \d\W+.{0,60}?)?items? *(\d\.\d\d(?: *(?:,|and|&) *(?:item *)?\d\.\d\d)*)(?:[ ,&]*(?:and )?\([a-f]\))*[ .:;–—-]*`)
	item10 = regexp.MustCompile(`(?i)^(?:part (?:i{1,3}|iv)\W+)?items? *(\d{1,2}[abc]?(?: *(?:,|and|&) *(?:item *)?\d{1,2}[abc]?)*)\b[ .:;–—-]*`)
	number = regexp.MustCompile(`(?i)\d\.\d\d|\d{1,2}[abc]?`)

	// contentsRow ends in a page number: "Item 1A. Risk Factors 12".
	contentsRow = regexp.MustCompile(`(?: |\.{2,})(?:\d{1,3}|[FS]-\d+)(?: ?[-–,] ?\d{1,3})?$`)
	// groupRow stands above the first section of a group, so it isn't part of the one before.
	groupRow = regexp.MustCompile(`(?i)^(?:part (?:i{1,3}|iv)|section \d)\b.{0,80}$`)
	lastRow  = regexp.MustCompile(`(?i)^(?:signatures?|exhibit index)\W*$`)
	// secondPart is how the sections in Part II of a 10-Q start. Their numbers repeat
	// those of Part I, and the line "Part II" itself is easy to miss.
	secondPart   = regexp.MustCompile(`(?i)^\W*(?:legal|risk|unregistered|issuer|repurchase|purchase|default|mine|submission|other|exhibit|removed|reserved)`)
	officersName = regexp.MustCompile(`(?i)^.*\bof certain officers\W*`)
	unfinished   = regexp.MustCompile(`(?i)(?:[;,]| (?:of|or|and|in|to|with|for|on|the))$`)
)

// captions are for companies that leave out the word "Item". The second number
// is for a 10-Q.
var captions = map[string][2]string{
	"business":                             {"1", ""},
	"risk factors":                         {"1A", "II-1A"},
	"cybersecurity":                        {"1C", ""},
	"properties":                           {"2", ""},
	"legal proceedings":                    {"3", "II-1"},
	"controls and procedures":              {"9A", "I-4"},
	"management's discussion and analysis": {"7", "I-2"},
	"management's discussion and analysis of financial condition and results of operations": {"7", "I-2"},
	"quantitative and qualitative disclosures about market risk":                            {"7A", "I-3"},
	"financial statements":                        {"", "I-1"},
	"financial statements and supplementary data": {"8", "I-1"},
}

type heading struct {
	keys        []string
	start, body int
	paged       bool // it ends in a page number
}

// sections divides the whole text by its headings. The first has no number: it is
// the cover page, or everything if there are no headings.
func sections(text, form string) []section {
	var find func(line span) (heading, bool)
	switch form {
	case "8-K":
		find = func(line span) (heading, bool) { return itemHeading(text, line, item8K, form) }
	case "10-K", "10-Q":
		find = func(line span) (heading, bool) { return itemHeading(text, line, item10, form) }
	default:
		return []section{{span: span{0, len(text)}}}
	}
	out := divide(text, form, find)
	if form != "8-K" && !slices.ContainsFunc(out, func(s section) bool { return len(s.keys) > 0 }) {
		out = divide(text, form, func(line span) (heading, bool) { return captionHeading(text, line, form) })
	}
	return out
}

// lineAt returns the line that starts here, without its line break.
func lineAt(text string, start int) span {
	if i := strings.IndexByte(text[start:], '\n'); i >= 0 {
		return span{start, start + i}
	}
	return span{start, len(text)}
}

func itemHeading(text string, line span, item *regexp.Regexp, form string) (heading, bool) {
	s := text[line.start:line.end]
	// Most lines aren't headings, and this is much faster than the pattern.
	if s == "" || !strings.ContainsRune("iIpPsS", rune(s[0])) {
		return heading{}, false
	}
	m := item.FindStringSubmatchIndex(s[:min(len(s), 300)])
	if m == nil {
		return heading{}, false
	}
	rest := s[m[1]:]
	// "Item 5.02 of this report" is the start of a sentence, not a heading.
	if r, _ := utf8.DecodeRuneInString(rest); rest != "" && (unicode.IsLower(r) || unicode.IsDigit(r) && form != "8-K" && !contentsRow.MatchString(s) || r == ',' || r == ')') {
		return heading{}, false
	}
	h := heading{start: line.start, paged: form != "8-K" && len(s) < 300 && contentsRow.MatchString(s)}
	var caption string
	caption, h.body = afterCaption(text, line.start+m[1], line.end, item)
	for _, k := range number.FindAllString(s[m[2]:m[3]], -1) {
		k = strings.ToUpper(k)
		if form == "10-Q" {
			part := "I-"
			if secondPart.MatchString(caption) || k == "1A" || k == "5" || k == "6" {
				part = "II-"
			}
			k = part + k
		}
		h.keys = append(h.keys, k)
	}
	return h, true
}

// afterCaption returns a section's name and where its text starts. The name may be
// on later lines than the number, or on one line with the text.
func afterCaption(text string, at, end int, item *regexp.Regexp) (caption string, body int) {
	const longest = 220 // bytes; the longest official name has about 170
	caption = text[at:end]
	next, whole := end, true
	if i := strings.Index(caption, ". "); i >= 0 && i < longest {
		caption, next, whole = caption[:i], at+i+2, false
	}
	// Names have no numbers, so this one runs into the news without a full stop:
	// "Other Events On May 5, 2026, the Company ...".
	if len(caption) > longest || strings.ContainsAny(caption, "0123456789") {
		caption = caption[:min(len(caption), longest)]
		// The name of Item 5.02 has words like "departure", so it must not look like news.
		return caption, at + len(officersName.FindString(caption))
	}
	if !whole {
		return caption, next
	}
	first := caption
	for range 3 {
		if caption != "" && !unfinished.MatchString(caption) {
			break
		}
		next = end
		for next < len(text) && text[next] == '\n' {
			next++
		}
		line := lineAt(text, next)
		s := text[line.start:line.end]
		if s == "" || len(s) > longest || item.MatchString(s) || strings.ContainsAny(s, "0123456789") {
			break
		}
		if caption, end = s, line.end; first == "" {
			first = s
		}
	}
	return first, end
}

func captionHeading(text string, line span, form string) (heading, bool) {
	if line.end-line.start > 100 {
		return heading{}, false
	}
	s := strings.ToLower(strings.TrimRight(text[line.start:line.end], " .:"))
	keys, ok := captions[strings.ReplaceAll(s, "’", "'")]
	key := keys[0]
	if form == "10-Q" {
		key = keys[1]
	}
	return heading{keys: []string{key}, start: line.start, body: line.end}, ok && key != ""
}

// divide ends each section at the next different heading. One that is repeated at
// the top of each page doesn't end it.
func divide(text, form string, find func(line span) (heading, bool)) []section {
	heads := []heading{{}}
	stop := len(text) // where the last section ends
	for start := 0; start < len(text); {
		line := lineAt(text, start)
		start = line.end + 1
		if h, ok := find(line); ok {
			stop = len(text)
			if slices.Equal(heads[len(heads)-1].keys, h.keys) {
				continue
			}
			if h.paged { // a row in the table of contents
				h.keys, h.body = nil, line.end
			}
			heads = append(heads, h)
		} else if stop == len(text) && line.end-line.start < 40 && lastRow.MatchString(text[line.start:line.end]) {
			stop = line.start
		}
	}
	out := make([]section, len(heads))
	longest := map[string]int{} // section number to its place in out
	for i, h := range heads {
		end := stop
		if i+1 < len(heads) {
			end = heads[i+1].start
		}
		s := trim(text, span{min(h.body, end), end})
		for {
			last := strings.LastIndexByte(text[s.start:s.end], '\n') + 1
			if i == 0 || !groupRow.MatchString(text[s.start+last:s.end]) {
				break
			}
			s = trim(text, span{s.start, s.start + last})
		}
		out[i] = section{h.keys, s}
		// In an 8-K, two headings one above the other share the text under them.
		if form == "8-K" && s.start == s.end && i+1 < len(heads) && len(h.keys) < 5 {
			heads[i+1].keys = slices.Concat(h.keys, heads[i+1].keys)
		}
		// A row in the table of contents has a name and perhaps a page, but no text.
		if !strings.ContainsFunc(text[s.start:s.end], unicode.IsLetter) {
			continue
		}
		for _, k := range h.keys {
			if j, ok := longest[k]; !ok || s.end-s.start > out[j].end-out[j].start {
				longest[k] = i
			}
		}
	}
	// If a number is still there twice, the shorter one is in the table of contents.
	for i := range out {
		var keys []string
		for _, k := range out[i].keys {
			if j, ok := longest[k]; ok && j == i {
				keys = append(keys, k)
			}
		}
		out[i].keys = keys
	}
	return out
}

// itemName turns "II-1A" into "Part II, Item 1A".
func itemName(key string) string {
	if part, item, ok := strings.Cut(key, "-"); ok {
		return "Part " + part + ", Item " + item
	}
	return "Item " + key
}
