package ask

import (
	"slices"
	"strings"
	"testing"
)

func TestOnlyClearSlipsAreCorrected(t *testing.T) {
	t.Parallel()
	for typed, want := range map[string]string{
		"earnigns": "earnings", "revenu": "revenue", "guidence": "guidance", "dividned": "dividend", "aquisition": "acquisition", "quater": "quarter",
		// Right already, or only another form.
		"earnings": "", "agreements": "", "layoff": "", "acquisitions": "", "liability": "", "bankruptcies": "",
		// Other words, and slips that could be anything.
		"divided": "", "earrings": "", "revenge": "", "directory": "", "acquire": "", "bleach": "", "martin": "", "contact": "", "erngs": "", "": "",
	} {
		if got := correct(typed); got != want {
			t.Errorf("%q became %q, want %q", typed, got, want)
		}
	}
	for _, w := range spelled {
		if got := correct(w); got != "" || realWords[w] {
			t.Errorf("%q is right, but became %q", w, got)
		}
	}
}

func TestACorrectionIsMentioned(t *testing.T) {
	t.Parallel()
	const note = `One word looked misspelled and was read as "earnings".`
	for question, want := range map[string]bool{
		"tesla earnigns 2025": true, "tesla earning 2025": false, "tesla earnings 2025": false,
	} {
		q := read(question)
		if q.Topic != "earnings" || q.Period == nil || q.Period.Year != 2025 || slices.Contains(q.Notes, note) != want {
			t.Errorf("%s: %s, notes %q", question, brief(q), q.Notes)
		}
	}
	if q := read("tesla <b>earnigns</b>"); strings.Contains(strings.Join(q.Notes, " "), "earnigns") {
		t.Error("the note repeats what was typed")
	}
}
