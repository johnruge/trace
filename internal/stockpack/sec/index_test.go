package sec

import "testing"

func TestFilingPageWithoutATimeIsRefused(t *testing.T) {
	const table = `<table class="tableFile"></table>`
	for name, page := range map[string]string{
		"missing":    table,
		"other fact": `<div class="infoHead">Filing Date</div><div class="info">2026-12-28 16:05:12</div>` + table,
		"no hour":    `<div class="infoHead">Accepted</div><div class="info">2026-12-28</div>` + table,
	} {
		if _, at, err := parseIndex([]byte(page)); err == nil {
			t.Errorf("%s: accepted as %v", name, at)
		}
	}
}
