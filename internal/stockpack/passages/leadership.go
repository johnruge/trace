package passages

import (
	"regexp"
	"slices"
	"strings"
)

// event is a sentence that may report a leadership change. It is used only to put
// passages in order: the rules can be wrong, so nothing is ever called a
// departure or an appointment.
type event struct {
	level      float64 // 0 if there is none, up to 4, or 6 for the job asked about
	at         int     // where the sentence starts
	verb, role string  // the words found
	job        bool    // it names the job asked about
}

const (
	roles   = `(?:vice president|chief (?:[a-z]+,? ){1,4}officers?|principal [a-z]+ officers?|president|general counsel|chair(?:man|woman|person)?|directors?|member of the board|C[EFOT]O)`
	changes = `(?:resign(?:ed|s|ing|ation)?|retir(?:e|es|ed|ing|ement)|step(?:ped|ping|s)? down|depart(?:ed|s|ing|ure)?|leav(?:e|es|ing)|terminated|removed|ceas(?:e|ed|es|ing) to (?:be|serve)|transition(?:ed|ing)? from|not (?:to |be )?(?:stand(?:ing)?|seek(?:ing)?) (?:for )?re-?election|passed away` +
		`|appoint(?:ed|s|ment)?|named|promoted|elected|succeed(?:s|ed)?|successor|(?:will|to) (?:join|assume|become|serve)|hired)`
)

var (
	role   = regexp.MustCompile(`(?i)\b` + roles + `\b`)
	change = regexp.MustCompile(`(?i)\b` + changes + `\b`)
	// changeOf has the change and the job close together: "appointed as our new CFO".
	changeOf = regexp.MustCompile(`(?i)\b` + changes + `\b[^,;]{0,60}\b` + roles + `\b`)
	leaving  = regexp.MustCompile(`(?i)\b(?:resign(?:ed|s|ing|ation)?|step(?:ped|ping|s)? down|passed away|not (?:to |be )?(?:stand(?:ing)?|seek(?:ing)?) (?:for )?re-?election)\b`)

	pay = regexp.MustCompile(`(?i)\b(?:compensat\w+|awards?|awarded|grant(?:s|ed)?|salary|bonus(?:es)?|equity|incentive|severance|restricted stock|shares|options)\b`)
	// Contract terms describe what would happen, not what did.
	contract    = regexp.MustCompile(`(?i)\b(?:vest(?:s|ed|ing)?|without cause|be terminated|good reason)\b`)
	conditional = regexp.MustCompile(`(?i)\b(?:if|unless|in the event|upon (?:a |any |his |her |such )?(?:termination|resignation|retirement))\b`)
	ifHead      = regexp.MustCompile(`(?i)^\W*(?:\([a-z]\) )?(?:if|unless|in the event)\b`)
	// Biographies list old jobs.
	past     = regexp.MustCompile(`(?i)\b(?:previously|prior to|from (?:[a-z]+ )?(?:19|20)\d\d (?:to|until|through)|since (?:19|20)\d\d)\b`)
	pastHead = regexp.MustCompile(`(?i)^\W*(?:prior to|previously|before|from (?:[a-z]+ )?(?:19|20)\d\d|since|(?:he|she|(?:mr|ms|mrs|dr)\. [^ ,]+)(?:, (?:age )?\d+,)? (?:has |was |had |also |most recently )*(?:previously|served|joined|held|began|worked))\b`)
	// "He was appointed President in 2017" is usually an old job too.
	pastYear = regexp.MustCompile(`(?i)^\W*(?:he|she|(?:mr|ms|mrs|dr)\. [^ ,]+) .*\bin (?:[a-z]+ )?(?:19|20)\d\d\b`)
	// These have words like "named" and "elected" but report nothing.
	boilerplate = regexp.MustCompile(`(?i)named executive|until [^.;]{0,60}successors?[^.;]{0,40}(?:elected|appointed|qualified)`)
)

// Looking for these first is much faster than the patterns, and most sentences
// have none.
var (
	roleHints   = []string{"officer", "president", "chair", "director", "counsel", "board", "ceo", "cfo", "coo", "cto"}
	changeHints = []string{"resign", "retir", "step", "depart", "leav", "terminat", "remov", "cease", "transition",
		"passed away", "appoint", "named", "promot", "elect", "succe", "join", "assume", "become", "serve", "hired"}
	leavingHints = []string{"resign", "step", "passed away", "re-election", "reelection"}
)

func hasAny(s string, words []string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(s, w) })
}

// findEvent returns the sentence most like news of a leadership change, above all
// of this job if there is one.
func findEvent(passage string, job *regexp.Regexp) (best event) {
	for start := 0; start < len(passage); {
		end := sentenceEnd(passage, start)
		sentence := strings.TrimLeft(passage[start:end], " \n")
		e := judge(strings.ReplaceAll(sentence, "\n", " "))
		if e.level > 0 && job != nil && job.MatchString(sentence) {
			e.level += 2
			e.job = true
		}
		if e.level > best.level {
			best = e
			best.at = end - len(sentence)
		}
		start = end
	}
	return best
}

func judge(s string) event {
	lower := strings.ToLower(s)
	if !hasAny(lower, leavingHints) && !(hasAny(lower, roleHints) && hasAny(lower, changeHints)) {
		return event{}
	}
	if strings.Contains(lower, "named executive") || strings.Contains(lower, "until ") {
		s = boilerplate.ReplaceAllString(s, " ")
	}
	e := event{verb: change.FindString(s)}
	if e.verb == "" || strings.Contains(lower, "family relationship") || strings.Contains(lower, "arrangement or understanding") || contract.MatchString(s) || ifHead.MatchString(s) || pastHead.MatchString(s) {
		return event{}
	}
	hasPay := pay.MatchString(s)
	if hasPay && conditional.MatchString(s) {
		return event{}
	}
	senior := -1.0
	for _, r := range role.FindAllString(s, -1) {
		if n := seniority(r); n > senior {
			senior, e.role = n, r
		}
	}
	near := changeOf.FindString(s)
	switch {
	case e.role == "":
		// "She gave notice that she will resign": the job is often in the next sentence.
		if e.verb = leaving.FindString(s); e.verb != "" && !hasPay {
			e.level = 1
		}
		return e
	case !strings.Contains(lower, " will ") && pastYear.MatchString(s):
		e.level = 1
		return e
	case near != "":
		e.verb = change.FindString(near)
		e.level = 3
		if hasPay || past.MatchString(s) {
			e.level = 2
		}
	case hasPay:
		return event{}
	case past.MatchString(s):
		e.level = 1
	default:
		e.level = 2.5
	}
	e.level += senior
	return e
}

// seniority puts the top jobs first and directors last.
func seniority(role string) float64 {
	switch role = strings.ToLower(role); {
	case role == "president", role == "ceo", role == "cfo", strings.HasPrefix(role, "chief executive"), strings.HasPrefix(role, "chief financial"):
		return 1
	case strings.HasPrefix(role, "director"), strings.HasPrefix(role, "member"), strings.HasPrefix(role, "chair"):
		return 0
	}
	return 0.5
}

// abbreviated reports whether s ends in a word whose full stop doesn't end a
// sentence, such as "Mr" or "J".
func abbreviated(s string) bool {
	word := s[strings.LastIndexAny(s, " \n(")+1:]
	switch word {
	case "Mrs", "Inc", "Corp", "Ltd", "Messrs", "U.S":
		return true
	}
	return len(word) > 0 && len(word) <= 2 && word[0] >= 'A' && word[0] <= 'Z'
}

// sentenceEnd returns where the sentence that starts here ends.
func sentenceEnd(s string, start int) int {
	for i := start; i < len(s); i++ {
		if strings.HasPrefix(s[i:], "\n\n") {
			return i + 2
		}
		if (s[i] == '.' || s[i] == '!' || s[i] == '?') && i+2 < len(s) && (s[i+1] == ' ' || s[i+1] == '\n') &&
			!(s[i+2] >= 'a' && s[i+2] <= 'z') && !abbreviated(s[max(start, i-8):i]) {
			return i + 1
		}
	}
	return len(s)
}
