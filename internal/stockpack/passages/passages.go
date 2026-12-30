// Package passages finds the parts of a filing's text that match a question.
package passages

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/johnruge/trace/internal/stockpack/topics"
)

// Query is what to look for in one document.
type Query struct {
	Form  string   // the filing's form, such as 8-K or 10-K/A
	Kind  string   // the document's type, such as 10-K or EX-99.1
	Items []string // the 8-K sections the SEC lists for this filing
	Topic string   // an ID from the topics package, or empty
	Item  string   // one section that was asked for by number
	Words []string // the rest of the question
	Job   string   // for leadership: CEO, CFO, COO or CTO, if one was named
}

type Passage struct {
	Start, End int // bytes in the text
	// The whole section it is in, for 8-Ks whose section is short.
	WholeStart, WholeEnd int
	Section              string  // such as "8-K Item 5.02" or "10-K Item 1A"; empty if unknown
	Why                  string  // which words or section matched
	Score                float64 // higher is better, comparable between documents
	FromTable            bool    // a guess: several numbers and few words
	Strong               bool    // more than a mention: in one of the topic's sections, or with several of its main words
	HasJob               bool    // the sentence about a change names the job asked about
}

// shortSection is the size in bytes under which a 10-K or 10-Q section probably
// only points somewhere else, such as to a note in the accounts.
const shortSection = 600

// shortNews is the size in bytes up to which an 8-K's section is given whole.
const shortNews = 3500

// noChange is how a 10-Q says that the last annual report has the details.
var noChange = regexp.MustCompile(`(?i)\bno (?:other )?(?:important|material|significant) (?:changes?|developments?)\b`)

// disclaimer is the standard warning in press releases. It mentions every topic,
// and says nothing about any, unless it is part of a passage with real numbers.
var disclaimer = regexp.MustCompile(`(?i)forward-looking (?:statement|information)|risks,? (?:and )?uncertainties|private securities litigation reform act`)

// amount is a sum of money or a percentage.
var amount = regexp.MustCompile(`(?i)[$€£]\s?\d|\d\s?(?:%|percent\b|[mb]illion\b)`)

// noteHeading starts a note to the accounts. In a list of contents it ends in a
// page number, and isn't one.
var noteHeading = regexp.MustCompile(`^note \d+\b.*[^\d\s]\s*$`)

var jobs = map[string]*regexp.Regexp{
	"CEO": regexp.MustCompile(`(?i)\bCEO\b|chief executive`), "CFO": regexp.MustCompile(`(?i)\bCFO\b|chief financial`),
	"COO": regexp.MustCompile(`(?i)\bCOO\b|chief operating`), "CTO": regexp.MustCompile(`(?i)\bCTO\b|chief technology`),
}

// JobIn returns the first job named in a question, as its initials.
func JobIn(question string) string {
	first, at := "", len(question)
	for name, re := range jobs {
		if m := re.FindStringIndex(question); m != nil && m[0] < at {
			first, at = name, m[0]
		}
	}
	return first
}

// candidate is a passage that may be returned.
type candidate struct {
	span
	section int    // its place in the list of searched sections
	key     string // the section's number, if known
	asked   bool   // it is in a section the topic or the question points to
	own     bool   // it is in the section that is only about the topic
	hits    uint32 // one bit for each word of the question that it has
	about   bool   // it has one of the topic's own words
	extra   int    // how many more of them it has
	core    int    // how many of the topic's main numbers it seems to give
	under   bool   // it is in a note to the accounts that is about the topic
	event   event  // for leadership only
	score   float64
}

// Search returns the best passages, best first. note says what a reader should
// know, such as that the section wasn't found so the whole text was searched.
func Search(text string, q Query, limit int) (found []Passage, note string) {
	topic, known := topics.Find(q.Topic)
	terms := newTerms(q.Words)
	if limit <= 0 || !known && q.Item == "" && len(terms) == 0 {
		return nil, ""
	}
	form := strings.TrimSuffix(strings.ToUpper(q.Form), "/A")
	exhibit := strings.HasPrefix(strings.ToUpper(q.Kind), "EX-")
	if exhibit {
		form = "" // press releases have no numbered sections
	}
	keys := sectionsFor(form, topic)
	if q.Item != "" && form != "" {
		if !slices.ContainsFunc(keys, func(k string) bool { return sameItem(k, q.Item) }) {
			topic = topics.Topic{} // the section asked for isn't about this topic
		}
		keys = []string{strings.ToUpper(q.Item)}
	}

	parts := sections(text, form)
	parts, note = choose(parts, keys, form, q)
	all := candidates(text, parts, keys, topic, terms, jobs[q.Job])
	kept := rank(text, all, terms, strings.HasPrefix(form, "10-"))
	if len(kept) == 0 {
		if len(parts) > 0 {
			note = join(note, nothing(len(terms) > 0))
		}
		return nil, note
	}
	if topic.ID == "leadership" && !slices.ContainsFunc(kept, func(c candidate) bool { return c.event.level > 0 }) {
		note = join(note, "No sentence here clearly reports a change of officer or director. It may be about pay.")
	}
	for _, c := range kept[:min(limit, len(kept))] {
		p := Passage{Start: c.start, End: c.end, Score: c.score, HasJob: c.event.job}
		place := ""
		switch {
		case exhibit:
			place = "Exhibit " + strings.ToUpper(q.Kind)[len("EX-"):]
		case c.key != "":
			place = itemName(c.key)
			p.Section = form + " " + place
		}
		// Start where the news starts, unless that would cut off a word asked for.
		if c.event.level > 0 && len(terms) == 0 {
			if i := strings.LastIndex(text[c.start:c.start+c.event.at], "\n\n"); i >= 0 {
				p.Start += i + 2
			}
		}
		if s := parts[c.section]; form == "8-K" && c.asked && s.end-s.start <= shortNews && (s.start < p.Start || s.end > p.End) {
			p.WholeStart, p.WholeEnd = s.start, s.end
		}
		p.Why = why(text[p.Start:p.End], place, c, topic, terms)
		switch {
		case topic.Own != "":
			p.Strong = c.asked && c.about
		default:
			p.Strong = len(topic.Core) == 0 || c.core > 1
		}
		p.FromTable = fromTable(text[p.Start:p.End])
		found = append(found, p)
	}
	return found, note
}

func sectionsFor(form string, t topics.Topic) []string {
	switch form {
	case "8-K":
		return t.Items
	case "10-K":
		return t.Annual
	case "10-Q":
		return t.Quarterly
	}
	return nil
}

// sameItem lets "1A" mean Part II, Item 1A of a 10-Q.
func sameItem(key, asked string) bool {
	return strings.EqualFold(key, asked) || strings.HasSuffix(key, "-"+strings.ToUpper(asked))
}

// matchKey returns which of a section's numbers was asked for, or "".
func matchKey(s section, keys []string) string {
	for _, k := range s.keys {
		if slices.ContainsFunc(keys, func(asked string) bool { return sameItem(k, asked) }) {
			return k
		}
	}
	return ""
}

// choose picks the sections to search. If the one to look in has no heading, that
// is all of them, and the note says so.
func choose(parts []section, keys []string, form string, q Query) (picked []section, note string) {
	if len(keys) == 0 {
		return parts, ""
	}
	var missing []string
	for _, s := range parts {
		if matchKey(s, keys) != "" {
			picked = append(picked, s)
		}
	}
	for _, k := range keys {
		if slices.ContainsFunc(picked, func(s section) bool { return matchKey(s, []string{k}) != "" }) {
			continue
		}
		// An 8-K may leave out a heading, but the SEC's list still has its number.
		listed := q.Item != "" || slices.Contains(q.Items, k)
		if listed && form == "8-K" || len(picked) == 0 && (form != "8-K" || len(q.Items) == 0) {
			missing = append(missing, itemName(k))
		}
	}
	switch {
	case len(missing) > 0:
		return parts, "No heading was found for " + strings.Join(missing, " or ") + ", so the whole document was searched."
	case len(picked) == 0:
		return nil, "This filing doesn't list a section for this topic."
	case form != "8-K":
		for _, s := range picked {
			if s.end-s.start < shortSection {
				note = join(note, itemName(matchKey(s, keys))+" is very short here and may point to another part of the filing.")
			}
		}
	}
	return picked, note
}

func candidates(text string, parts []section, keys []string, topic topics.Topic, terms []term, job *regexp.Regexp) []candidate {
	var out []candidate
	for i, s := range parts {
		key := matchKey(s, keys)
		asked := key != ""
		if key == "" && len(s.keys) > 0 {
			key = s.keys[0]
		}
		// Outside the topic's own section, something must show it is about the topic.
		confirm := topic.Confirm
		if len(confirm) == 0 && !asked {
			confirm = topic.Say
		}
		under := false
		for _, p := range split(text, s.start, s.end) {
			c := candidate{span: p, section: i, key: key, asked: asked, own: asked && key == topic.Own}
			lower := strings.ToLower(text[p.start:p.end])
			c.hits = hits(lower, terms)
			// With nothing to look for, only the section asked for will do.
			first, _, _ := strings.Cut(lower, "\n")
			if noteHeading.MatchString(first) {
				under = countStarting(first, confirm) > 0
			}
			if len(topic.Core) > 0 && amount.MatchString(text[p.start:p.end]) {
				c.core = countStarting(lower, topic.Core)
			}
			c.under, c.extra = under, countStarting(lower, confirm)-1
			c.about = c.own || len(confirm) == 0 && (asked || len(terms) > 0) || c.extra >= 0 || under || len(confirm) == 0 && c.core > 1
			if topic.ID == "leadership" {
				c.event = findEvent(text[p.start:p.end], job)
				// The section also covers pay, so its words alone don't make it a change.
				c.about = c.event.level > 0 || c.about && asked && len(terms) > 0
			}
			out = append(out, c)
		}
	}
	return out
}

// rank scores the passages and drops those that don't match. Rare words count
// more, so "the" hardly counts. The total is a share of what a perfect passage
// would get, so long and short documents can be compared. In a report's own
// section on the topic, words from the standard warning are the answer.
func rank(text string, all []candidate, terms []term, report bool) []candidate {
	weights := make([]float64, len(terms))
	total := 0.0
	for j := range terms {
		n := 0
		for _, c := range all {
			if c.hits&(1<<j) != 0 {
				n++
			}
		}
		weights[j] = math.Log(1 + float64(len(all))/float64(max(n, 1)))
		total += weights[j]
	}
	share := func(hits uint32) (sum float64) {
		for j, w := range weights {
			if hits&(1<<j) != 0 {
				sum += w / total
			}
		}
		return sum
	}
	aboutSection := map[int]bool{}
	for _, c := range all {
		aboutSection[c.section] = aboutSection[c.section] || c.about
	}
	var kept []candidate
	for _, c := range all {
		warning := len(terms) == 0 && !(report && c.asked) && disclaimer.MatchString(text[c.start:c.end])
		if warning && !amount.MatchString(text[c.start:c.end]) {
			continue
		}
		if len(terms) > 0 && (c.hits == 0 || !aboutSection[c.section]) || len(terms) == 0 && !c.about {
			continue
		}
		// The warning can be so long that it is split, and only one part says what it is.
		warning = warning || len(terms) == 0 && !(report && c.asked) && disclaimer.MatchString(paragraphAround(text, c.start, c.end))
		c.score = 10*share(c.hits) + c.event.level
		if c.about {
			c.score++
		}
		if c.asked {
			c.score++
		}
		if len(terms) == 0 && c.event.level == 0 {
			c.score += float64(min(max(c.extra, 0), 3))/2 + float64(min(c.core, 4))
		}
		if c.under {
			c.score++
		}
		if c.own {
			c.score++
		}
		if warning || noChange.MatchString(text[c.start:c.end]) {
			c.score /= 2
		}
		if first, _, more := strings.Cut(text[c.start:c.end], "\n"); more && isHeading(first) {
			c.score += share(hits(strings.ToLower(first), terms))
		}
		kept = append(kept, c)
	}
	// Stable, so equal scores keep the document's order.
	slices.SortStableFunc(kept, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
	return kept
}

// paragraphAround returns the whole paragraph that a passage is part of, or as much
// of it as isn't too long to look through for every passage.
func paragraphAround(text string, start, end int) string {
	const most = 4000
	from, to := max(0, start-most), min(len(text), end+most)
	if i := strings.LastIndex(text[from:start], "\n\n"); i >= 0 {
		from += i
	}
	if i := strings.Index(text[end:to], "\n\n"); i >= 0 {
		to = end + i
	}
	return text[from:to]
}

// why says only where the passage is and which words were found. It never says
// what happened, because the rules can be wrong about that.
func why(passage, place string, c candidate, topic topics.Topic, terms []term) string {
	var seen []string
	add := func(w string) {
		if w != "" && len(seen) < 6 && !slices.ContainsFunc(seen, func(s string) bool { return strings.EqualFold(s, w) }) {
			seen = append(seen, w)
		}
	}
	for j, t := range terms {
		if c.hits&(1<<j) == 0 {
			continue
		}
		for w := range strings.FieldsFuncSeq(passage, notWord) {
			if t.fits(strings.ToLower(w)) {
				add(w)
				break
			}
		}
	}
	if c.event.level > 0 {
		add(c.event.verb)
		add(c.event.role)
	} else if len(terms) == 0 {
		lower := strings.ToLower(passage)
		confirm := topic.Confirm
		if len(confirm) == 0 && !c.asked {
			confirm = topic.Say
		}
		for _, w := range confirm {
			add(starting(lower, w))
		}
	}
	words := strings.Join(seen, ", ")
	if place == "" || words == "" {
		return place + words
	}
	return place + "; " + words
}

func nothing(words bool) string {
	if words {
		return "No passage here has the words asked for and is about the topic."
	}
	return "Nothing here mentions this topic."
}

func join(a, b string) string { return strings.TrimSpace(a + " " + b) }

// fromTable guesses from the mix: a table has several numbers and few words.
func fromTable(s string) bool {
	numbers, words := 0, 0
	for w := range strings.FieldsFuncSeq(s, unicode.IsSpace) {
		if strings.ContainsAny(w, "0123456789") {
			numbers++
		} else if strings.ContainsFunc(w, unicode.IsLetter) {
			words++
		}
	}
	return numbers >= 4 && words <= 2*numbers
}
