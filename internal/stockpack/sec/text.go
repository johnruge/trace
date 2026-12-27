package sec

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// Text turns a filing into plain text. Quotes will later be checked against
// this, so it keeps every visible word and only tidies the spacing.
func Text(content []byte, contentType string) (string, error) {
	s, err := decode(content, contentType)
	if err != nil {
		return "", err
	}
	if looksLikeHTML(s) {
		root, err := html.Parse(strings.NewReader(s))
		if err != nil {
			return "", err
		}
		s = plain(root)
	}
	// Postgres text cannot hold invalid UTF-8 or zero bytes.
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
	return tidy(s), nil
}

// decode reads old encodings, such as Windows-1252, into UTF-8.
func decode(content []byte, contentType string) (string, error) {
	r, err := charset.NewReader(bytes.NewReader(content), contentType)
	if err != nil {
		return "", fmt.Errorf("unknown text encoding: %w", err)
	}
	decoded, err := io.ReadAll(r)
	return string(decoded), err
}

func looksLikeHTML(s string) bool {
	head := strings.ToLower(s[:min(len(s), 4096)])
	return strings.Contains(head, "<html") || strings.Contains(head, "<!doctype html") ||
		strings.Contains(head, "<body") || strings.Contains(head, "<div") || strings.Contains(head, "<p")
}

// unseen reports whether a reader of the page never sees this element.
func unseen(n *html.Node) bool {
	style := strings.ReplaceAll(strings.ToLower(attr(n, "style")), " ", "")
	return hidden[n.Data] || strings.Contains(style, "display:none")
}

var newLine = map[string]bool{
	"address": true, "blockquote": true, "br": true, "center": true, "dd": true, "div": true, "dl": true,
	"dt": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "hr": true,
	"li": true, "ol": true, "p": true, "pre": true, "table": true, "tr": true, "ul": true,
}

// ix:header holds machine-readable tags that a reader never sees.
var hidden = map[string]bool{"script": true, "style": true, "head": true, "ix:header": true, "noscript": true, "template": true}

// oneBreak elements start a new line without leaving a blank one.
var oneBreak = map[string]bool{"br": true, "tr": true, "li": true, "hr": true}

var spaces = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ")

func plain(root *html.Node) string {
	var b strings.Builder
	var walk func(n *html.Node, inCell bool)
	walk = func(n *html.Node, inCell bool) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(spaces.Replace(n.Data)) // line breaks in the source are just spaces
			return
		case html.ElementNode:
			if unseen(n) {
				return
			}
			if n.Data == "sup" {
				b.WriteByte(' ') // or the footnote mark in 28,095¹ would read 28,0951
			}
		}
		if n.Data == "td" || n.Data == "th" {
			inCell = true
		}
		// Inside a table cell, paragraphs become spaces so each row stays on one line.
		gap := ""
		if newLine[n.Data] {
			gap = "\n"
			if inCell && n.Data != "tr" {
				gap = " "
			}
		}
		b.WriteString(gap)
		for c := range n.ChildNodes() {
			walk(c, inCell)
		}
		switch {
		case n.Data == "td" || n.Data == "th":
			b.WriteByte(' ')
		case !oneBreak[n.Data]:
			b.WriteString(gap)
		}
	}
	walk(root, false)
	return b.String()
}

// tidy collapses runs of spaces, and leaves at most one blank line in a row.
func tidy(s string) string {
	var b strings.Builder
	blank := 0
	for line := range strings.Lines(s) {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			blank++
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
			if blank > 0 {
				b.WriteByte('\n')
			}
		}
		blank = 0
		b.WriteString(line)
	}
	return b.String()
}
