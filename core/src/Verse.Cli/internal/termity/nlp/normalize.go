package nlp

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Normalize prepares an input line for matching without any third-party
// Unicode library: full-width ASCII and common CJK punctuation are folded to
// ASCII, Latin text is lowercased, and whitespace is collapsed.
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\u3000':
			b.WriteByte(' ')
		case r >= 0xFF01 && r <= 0xFF5E:
			b.WriteRune(r - 0xFEE0)
		default:
			if folded, ok := punctuation[r]; ok {
				b.WriteString(folded)
			} else {
				b.WriteRune(r)
			}
		}
	}
	return collapseSpace(strings.ToLower(b.String()))
}

var punctuation = map[rune]string{
	'，': ",", '、': ",", '。': ".", '：': ":", '；': ";",
	'！': "!", '？': "?", '（': "(", '）': ")",
	'「': "\"", '」': "\"", '『': "\"", '』': "\"",
	'—': "-", '－': "-", '　': " ",
}

func collapseSpace(s string) string {
	fields := strings.Fields(s)
	return strings.Join(fields, " ")
}

func isASCIIWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_'
}

// latinAlias reports whether an alias needs ASCII word boundaries. CJK and
// Japanese aliases are matched as substrings; Latin aliases must not match
// inside another word ("core" must not match "score").
func latinAlias(alias string) bool {
	if alias == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(alias)
	last, _ := utf8.DecodeLastRuneInString(alias)
	return isASCIIWordByte(byte(first)) && isASCIIWordByte(byte(last))
}

// findAlias returns the byte index of alias in s, with word boundaries for
// Latin aliases.
func findAlias(s, alias string) (int, bool) {
	if alias == "" {
		return 0, false
	}
	from := 0
	for {
		idx := strings.Index(s[from:], alias)
		if idx < 0 {
			return 0, false
		}
		idx += from
		if !latinAlias(alias) {
			return idx, true
		}
		var before, after byte = ' ', ' '
		if idx > 0 {
			before = s[idx-1]
		}
		end := idx + len(alias)
		if end < len(s) {
			after = s[end]
		}
		if !isASCIIWordByte(before) && !isASCIIWordByte(after) {
			return idx, true
		}
		from = idx + 1
	}
}

// removeAlias removes exactly one occurrence of alias from s, replacing it
// with a space so adjacent tokens do not fuse.
func removeAlias(s, alias string) string {
	idx, ok := findAlias(s, alias)
	if !ok {
		return s
	}
	return collapseSpace(s[:idx] + " " + s[idx+len(alias):])
}

// removeStopwords drops polite markers, particles and filler words. Latin
// stopwords use word boundaries; CJK stopwords are folded out directly.
func removeStopwords(s string) string {
	words := stopwords()
	// Longest first: "切到" must be removed before its suffix "到", etc.
	sort.SliceStable(words, func(i, j int) bool {
		return utf8.RuneCountInString(words[i]) > utf8.RuneCountInString(words[j])
	})
	for _, word := range words {
		if latinAlias(word) {
			for {
				idx, ok := findAlias(s, word)
				if !ok {
					break
				}
				s = collapseSpace(s[:idx] + " " + s[idx+len(word):])
			}
			continue
		}
		s = strings.ReplaceAll(s, word, " ")
	}
	return collapseSpace(s)
}

// latinTokens extracts Latin word tokens from a normalized line for the typo
// fallback matcher.
func latinTokens(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if isASCIIWordByte(b) || b == '-' {
			cur.WriteByte(b)
			continue
		}
		flush()
	}
	flush()
	return out
}

// damerauLevenshtein is the optimal string alignment distance used for typo
// tolerance in Latin aliases (adjacent transpositions count as one edit).
func damerauLevenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev, cur := make([]int, len(rb)+1), make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min3(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				cur[j] = min(cur[j], prev[j-2]+1)
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

func min3(a, b, c int) int {
	if a > b {
		a = b
	}
	if a > c {
		a = c
	}
	return a
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
