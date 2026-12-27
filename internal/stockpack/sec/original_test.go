package sec_test

import (
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/johnruge/trace/internal/stockpack/sec"
	"golang.org/x/net/html"
)

func TestTextSeparatesFootnoteMarks(t *testing.T) {
	t.Parallel()
	got, err := sec.Text([]byte(`<p>Revenue was 28,095<sup>1</sup>, up <b>5</b>%.</p>`), "text/html")
	if want := "Revenue was 28,095 1, up 5%."; err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func noSpace(s string) string {
	return strings.Join(strings.FieldsFunc(s, unicode.IsSpace), "")
}

// marks returns the text in the page's marks, and how many have the ID.
func marks(t *testing.T, page []byte) (text string, ids int) {
	t.Helper()
	root, err := html.Parse(strings.NewReader(string(page)))
	if err != nil {
		t.Fatal(err)
	}
	for n := range root.Descendants() {
		if n.Data != "mark" || n.Type != html.ElementNode {
			continue
		}
		for _, a := range n.Attr {
			if a.Key == "id" && a.Val == "passage" {
				ids++
			}
		}
		text += n.FirstChild.Data
	}
	return noSpace(text), ids
}

func TestOriginalMarksThePassage(t *testing.T) {
	t.Parallel()
	const page = `<html><head><title>Hidden</title><style>td { color: red }</style></head><body>
<ix:header><p>machine data</p></ix:header><div style="display: none">also hidden</div>
<p>Café &amp; Bar’s “report” — €5&nbsp;million</p><svg><text>drawing</text></svg><select><option>choice</select>
<table><tr><td><p>Revenue</p></td><td>$</td><td>28,095<sup>1</sup></td></tr><tr><td>Net&#160;income</td><td>$</td><td>1,373</td></tr></table>
<p>The <b>new</b> chief starts <ix:nonNumeric name="x">May&nbsp;1</ix:nonNumeric>.</p></body></html>`
	for name, tc := range map[string]struct{ content, kind, passage string }{
		"in a cell":         {page, "text/html", "28,095"},
		"across cells":      {page, "text/html", "Revenue $ 28,095 1\nNet income $ 1,373"},
		"entities":          {page, "text/html", "& Bar’s “report” — €5 million"},
		"across elements":   {page, "text/html", "The new chief starts May 1."},
		"Windows encoding":  {"<html><p>It\x92s 5\x96 6</p><p>Next one</p>", "text/html", "Next one"},
		"bad bytes":         {"<html><p>a\xff\xffb \x00c</p><p>Next one</p>", "text/html; charset=utf-8", "Next one"},
		"plain text":        {"A <b> & C\n\n\n   Total      5\nEnd", "text/plain", "Total 5"},
		"plain with entity": {"&amp; stays. Next", "text/plain", "stays."},
	} {
		text, err := sec.Text([]byte(tc.content), tc.kind)
		start := strings.Index(text, tc.passage)
		if err != nil || start < 0 {
			t.Fatalf("%s: %v, not in %q", name, err, text)
		}
		out, marked, err := sec.Original([]byte(tc.content), tc.kind, text, start, start+len(tc.passage))
		if err != nil || !marked {
			t.Errorf("%s: marked %v, %v", name, marked, err)
			continue
		}
		if got, ids := marks(t, out); got != noSpace(tc.passage) || ids != 1 {
			t.Errorf("%s: marked %q with %d IDs", name, got, ids)
		}
	}
}

// An older version of Text put spaces in other places.
func TestOriginalWithOlderText(t *testing.T) {
	t.Parallel()
	const text = "Revenue 28,0951\n\nIt rose."
	start := strings.Index(text, "It rose")
	out, marked, err := sec.Original([]byte("<html><p>Revenue 28,095<sup>1</sup></p><p>It rose.</p>"), "text/html", text, start, len(text))
	if got, _ := marks(t, out); err != nil || !marked || got != "Itrose." {
		t.Errorf("marked %q, %v", got, err)
	}
}

func TestOriginalWithoutAMark(t *testing.T) {
	t.Parallel()
	const page = `<html><p>Some text.</p><svg><text>drawing</text></svg></html>`
	text, _ := sec.Text([]byte(page), "text/html")
	for name, at := range map[string][2]int{
		"nothing asked": {0, 0}, "backwards": {5, 2}, "negative": {-1, 4}, "past the end": {0, 999},
		"only a space": {4, 5}, "in a removed part": {strings.Index(text, "drawing"), len(text)},
	} {
		out, marked, err := sec.Original([]byte(page), "text/html", text, at[0], at[1])
		if err != nil || marked || strings.Contains(string(out), "<mark") || !strings.Contains(string(out), "Some text.") {
			t.Errorf("%s: marked %v, %v: %s", name, marked, err, out)
		}
	}
}

func TestOriginalRemovesDanger(t *testing.T) {
	t.Parallel()
	const page = `<html><head><base href="//evil.example"><meta http-equiv="refresh" content="0;url=//evil.example">
<link rel="stylesheet" href="//evil.example/a.css">
<style>@import "//evil.example/b.css"; @im\port "//evil.example/c.css"; td { color: green; background: u\rl(//evil.example/d) }
 p { background: uurl(x)rl(//evil.example/e); background: image-set("//evil.example/f" 1x) } <\/style><b onclick=evil()></style></head>
<body onload="evil()"><script>evil()</script><p onclick="evil()" id="passage" style="color: blue; position:/**/fixed; background: URL('//evil.example/g')">Kept words</p>
<a href="//evil.example/h">outside</a><a href=" javascript:evil()">code</a><a href="#part2" target="_top">inside</a><a name="part2"></a>
<iframe src="//evil.example/i"></iframe><object data="//evil.example/j"></object><embed src="//evil.example/k"><img src="//evil.example/l" onerror="evil()">
<form action="//evil.example/m"><input name="q" value="evil">form words</form><video src="//evil.example/n"></video>
<svg><style><img src=x onerror=evil()></style><a href="//evil.example/o">evil</a></svg><math><mtext><script>evil()</script></mtext></math>
<noscript><p>evil</p></noscript><xmp><script>evil()</script></xmp><ix:header>evil</ix:header>
<table background="//evil.example/p"><tr><td colspan="2" style="text-align: right">1</td></tr></table></body></html>`
	out, _, err := sec.Original([]byte(page), "text/html", "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{"Kept words", "outside", "form words", `href="#part2"`, `name="part2"`, `<td colspan="2" style="text-align: right">`, "color: blue", "color: green"} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %q in %s", want, got)
		}
	}
	if bad := regexp.MustCompile(`(?i)url\s*\(|@import|javascript:|position:\s*fixed|image-set`).FindString(got); bad != "" {
		t.Errorf("kept %q in %s", bad, got)
	}
	root, err := html.Parse(strings.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	allowed := regexp.MustCompile(`^(html|head|meta|title|style|body|div|p|a|b|table|tbody|tr|td)$`)
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if !allowed.MatchString(n.Data) {
			t.Errorf("kept the element %s", n.Data)
		}
		for _, a := range n.Attr {
			if strings.HasPrefix(a.Key, "on") || a.Key == "src" || a.Key == "background" || a.Key == "id" && a.Val == "passage" || a.Key == "href" && a.Val[0] != '#' {
				t.Errorf("kept %s=%q on %s", a.Key, a.Val, n.Data)
			}
		}
	}
}
