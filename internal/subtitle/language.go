package subtitle

import "strings"

var commonWords = map[string][]string{
	"ind": {"yang", "tidak", "aku", "kau", "kamu", "dan", "ini", "itu", "akan", "dengan", "untuk", "bisa", "dia", "apa", "kita", "saya"},
	"eng": {"the", "you", "and", "is", "to", "of", "that", "it", "what", "this", "we", "are", "have", "not", "my", "for"},
}

// Language guesses the ISO 639-2 code from common words. It returns "und"
// (undetermined) when it is neither Indonesian nor English.
func (f *File) Language() string {
	lookup := map[string]string{}
	for lang, words := range commonWords {
		for _, w := range words {
			lookup[w] = lang
		}
	}
	hits, total := map[string]int{}, 0
	for _, c := range f.Cues {
		for _, w := range strings.FieldsFunc(strings.ToLower(c.Text), func(r rune) bool { return r < 'a' || r > 'z' }) {
			total++
			hits[lookup[w]]++
		}
	}
	best := "ind"
	if hits["eng"] > hits["ind"] {
		best = "eng"
	}
	if total == 0 || float64(hits[best])/float64(total) < 0.08 {
		return "und"
	}
	return best
}
