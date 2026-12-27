// Package passages finds the parts of a filing's text that match a question.
package passages

// Query is what to look for in one document.
type Query struct {
	Form  string   // the filing's form, such as 8-K or 10-K/A
	Kind  string   // the document's type, such as 10-K or EX-99.1
	Items []string // the 8-K sections the SEC lists for this filing
	Topic string   // an ID from the topics package, or empty
	Item  string   // one 8-K section that was asked for by number
	Words []string // the rest of the question
}

type Passage struct {
	Start, End int     // bytes in the text
	Section    string  // such as "8-K Item 5.02" or "10-K Item 1A"; empty if unknown
	Why        string  // which words or section matched
	Score      float64 // higher is better, comparable between documents
	FromTable  bool    // a guess: several numbers and few words
}

// Search returns the best passages, best first. note says what a reader should
// know, such as that the section wasn't found so the whole text was searched.
func Search(text string, q Query, limit int) (found []Passage, note string) { return nil, "" }
