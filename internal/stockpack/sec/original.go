package sec

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// The marked passage stays easy to see whatever the filing's own styles say.
const (
	pageStart = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Filing</title></head><body>
`
	pageEnd = `
<style>
html { background: #fff; color: #111; }
body { max-width: 60rem; margin: 0 auto; padding: 1rem; font-family: serif; line-height: 1.4; }
pre { white-space: pre-wrap; }
mark { background: #ffe58a !important; color: #111 !important; text-decoration: underline !important; }
#passage { scroll-margin-top: 4rem; }
</style>
</body></html>
`
)

// Original returns a saved filing as a page that is safe to show, with the bytes
// start to end of text marked. The first piece has the ID "passage". text is what
// Text returned when the filing was saved, perhaps by an older version of it.
//
// The marking is false if nothing was marked: nothing was asked for, or the place
// couldn't be found for certain. An unmarked page is better than a wrong mark.
func Original(content []byte, contentType, text string, start, end int) (page []byte, marked bool, err error) {
	s, err := decode(content, contentType)
	if err != nil {
		return nil, false, err
	}
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
	root := &html.Node{Type: html.ElementNode, Data: "pre"} // for a plain text file
	if looksLikeHTML(s) {
		if root, err = html.Parse(strings.NewReader(s)); err != nil {
			return nil, false, err
		}
	} else {
		root.AppendChild(&html.Node{Type: html.TextNode, Data: s})
	}

	if start < 0 || start >= end || end > len(text) {
		return draw(root, 0, 0).page(), false, nil
	}
	for !utf8.RuneStart(text[start]) && start > 0 {
		start--
	}
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end++
	}
	// Text changes only the spacing, so the other characters are in the same order
	// in both. Counting them finds the passage.
	first := countVisible(text[:start])
	want := visible(text[start:end])
	d := draw(root, first, first+utf8.RuneCountInString(want))
	if d.count != countVisible(text) || d.found.String() != want || !d.marked {
		return draw(root, 0, 0).page(), false, nil
	}
	return d.page(), true, nil
}

// visible removes the spacing.
func visible(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func countVisible(s string) (n int) {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// drawing writes a cleaned copy of a page.
type drawing struct {
	out      strings.Builder
	from, to int // the characters to mark, not counting spaces
	count    int // characters so far
	found    strings.Builder
	marked   bool
}

func draw(root *html.Node, from, to int) *drawing {
	d := &drawing{from: from, to: to}
	d.node(root, true)
	return d
}

func (d *drawing) page() []byte { return []byte(pageStart + d.out.String() + pageEnd) }

func set(names string) map[string]bool {
	m := map[string]bool{}
	for _, n := range strings.Fields(names) {
		m[n] = true
	}
	return m
}

// Only what is listed here is kept, so a trick with an unusual tag or attribute
// has nothing to work with. Other tags are left out but their text stays.
var (
	keepTag = set(`a abbr address article aside b big blockquote br caption center cite code col colgroup dd del div dl dt em
		font footer h1 h2 h3 h4 h5 h6 header hr i ins li main ol p pre s section small span strike strong sub sup
		table tbody td tfoot th thead tr tt u ul`)
	keepAttr = set(`align bgcolor border cellpadding cellspacing class color colspan dir face height id lang name nowrap
		rowspan size start style title type valign value width`)
	noEnd = set(`br col hr`)
	// dropTag elements are left out with everything in them.
	dropTag = set(`applet audio button canvas embed frame frameset iframe img input link math meta object
		select svg textarea video`)
)

// node writes one element. It must visit text in the same order as plain, and skip
// the same elements. If show is false, text is counted but not written.
func (d *drawing) node(n *html.Node, show bool) {
	switch n.Type {
	case html.TextNode:
		d.text(n.Data, show)
		return
	case html.CommentNode, html.DoctypeNode:
		return
	case html.ElementNode:
		if n.Data == "style" && show {
			d.style(n)
		}
		if n.Data == "head" {
			for c := range n.ChildNodes() {
				if c.Type == html.ElementNode && c.Data == "style" {
					d.style(c)
				}
			}
		}
		if unseen(n) {
			return
		}
	}
	show = show && !dropTag[n.Data] && n.Namespace == ""
	tag := n.Data
	if tag == "body" {
		tag = "div" // the page has its own body; this keeps the filing's fonts
	}
	keep := show && n.Type == html.ElementNode && keepTag[tag]
	if keep {
		d.out.WriteString("<" + tag)
		d.attributes(n)
		d.out.WriteString(">")
	}
	for c := range n.ChildNodes() {
		d.node(c, show)
	}
	if keep && !noEnd[tag] {
		d.out.WriteString("</" + tag + ">")
	}
}

func (d *drawing) attributes(n *html.Node) {
	for _, a := range n.Attr {
		value := a.Val
		switch {
		case a.Namespace != "" || (a.Key == "id" || a.Key == "name") && value == "passage":
			continue // only our mark may have that ID
		case a.Key == "href" && strings.HasPrefix(strings.TrimSpace(value), "#"):
			value = strings.TrimSpace(value)
		case !keepAttr[a.Key]:
			continue
		case a.Key == "style":
			value = cleanCSS(value)
		}
		d.out.WriteString(" " + a.Key + `="` + html.EscapeString(value) + `"`)
	}
}

// text writes escaped text, with the part inside the wanted range marked.
func (d *drawing) text(s string, show bool) {
	from, to := -1, -1 // the marked bytes of s
	for i, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		if d.count >= d.from && d.count < d.to {
			if from < 0 {
				from = i
			}
			to = i + utf8.RuneLen(r)
			d.found.WriteRune(r)
		}
		d.count++
	}
	if !show {
		return
	}
	if from < 0 {
		d.out.WriteString(html.EscapeString(s))
		return
	}
	mark := "<mark>"
	if !d.marked {
		mark = `<mark id="passage">`
		d.marked = true
	}
	d.out.WriteString(html.EscapeString(s[:from]) + mark + html.EscapeString(s[from:to]) + "</mark>" + html.EscapeString(s[to:]))
}

func (d *drawing) style(n *html.Node) {
	var css strings.Builder
	for c := range n.ChildNodes() {
		css.WriteString(c.Data)
	}
	d.out.WriteString("<style>" + cleanCSS(css.String()) + "</style>")
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?(?:\*/|$)`)
	cssImport  = regexp.MustCompile(`(?i)@import[^;]*;?`)
	// cssLoad are the functions that can fetch something or, in old browsers, run code.
	cssLoad  = regexp.MustCompile(`(?i)[\w-]*(?:url|src|image|image-set|expression)\s*\([^)]*\)?`)
	cssFixed = regexp.MustCompile(`(?i)position\s*:\s*(?:fixed|sticky)`)
	// Without backslashes nothing can be spelled in a hidden way, and without < a
	// style can't end early and become part of the page.
	cssPlain = strings.NewReplacer(`\`, " ", "<!--", " ", "-->", " ", "<", " ")
)

// cleanCSS removes what could load a file or cover the page. Everything is
// replaced, not just cut out, so the pieces around it can't join into something new.
func cleanCSS(s string) string {
	s = cssPlain.Replace(cssComment.ReplaceAllString(s, " "))
	s = cssImport.ReplaceAllString(s, " ")
	s = cssLoad.ReplaceAllString(s, "none")
	return cssFixed.ReplaceAllString(s, "position: static")
}
