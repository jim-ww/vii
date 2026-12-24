package editor

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Fuzzy matching for pickers and menus. A query is split into terms at
// spaces; every term must match as a subsequence. Matching ignores case
// unless the term has an upper-case letter. Scores favor matches at the
// start, after separators and at camelCase humps, and consecutive
// characters; gaps cost a little.

const (
	scoreMatch       = 16
	bonusBoundary    = 10 // after / _ - . space, or at the start
	bonusCamel       = 8
	bonusConsecutive = 10
	penaltyGapStart  = 3 // opening a gap
	penaltyGapExtend = 1 // each further skipped character, up to 8
	bonusFirstChar   = 4
)

// fuzzyMatch scores text against a query; ok is false if a term doesn't
// match.
func fuzzyMatch(query, text string) (score int, ok bool) {
	return matchTerms(strings.Fields(query), text)
}

func matchTerms(terms []string, text string) (score int, ok bool) {
	for _, term := range terms {
		s, ok := matchTerm(term, text)
		if !ok {
			return 0, false
		}
		score += s
	}
	return score, true
}

func gapPenalty(gap int) int {
	if gap <= 0 {
		return 0
	}
	return penaltyGapStart + penaltyGapExtend*min(gap-1, 8)
}

func matchTerm(term, text string) (int, bool) {
	fold := !hasUpper(term)
	if isASCII(term) {
		if !asciiSubsequence(term, text, fold) {
			return 0, false
		}
		if isASCII(text) {
			return scoreASCII(term, text, fold), true
		}
		return scoreTerm(term, text, fold)
	}
	// Fast rejection: every term rune must appear in order.
	ti := 0
	for _, r := range term {
		found := false
		for ti < len(text) {
			c, size := utf8.DecodeRuneInString(text[ti:])
			ti += size
			if equalRune(c, r, fold) {
				found = true
				break
			}
		}
		if !found {
			return 0, false
		}
	}
	return scoreTerm(term, text, fold)
}

// asciiSubsequence reports whether the ASCII term occurs in text in
// order, comparing bytes.
func asciiSubsequence(term, text string, fold bool) bool {
	j := 0
	for i := 0; i < len(term); i++ {
		b := term[i]
		for {
			if j >= len(text) {
				return false
			}
			c := text[j]
			j++
			if c == b || fold && lowerASCII[c] == b {
				break
			}
		}
	}
	return true
}

var lowerASCII = func() (t [256]byte) {
	for i := range t {
		t[i] = byte(i)
		if 'A' <= i && i <= 'Z' {
			t[i] = byte(i) + 'a' - 'A'
		}
	}
	return
}()

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// scoreASCII is scoreTerm for ASCII term and text, on bytes.
func scoreASCII(term, text string, fold bool) int {
	eq := func(c, b byte) bool { return c == b || fold && lowerASCII[c] == b }
	bonus := func(j int) int {
		if j == 0 {
			return bonusBoundary
		}
		p, c := text[j-1], text[j]
		switch {
		case p == '/' || p == '_' || p == '-' || p == '.' || p == ' ' || p == '\\' || p == ':':
			return bonusBoundary
		case 'a' <= p && p <= 'z' && 'A' <= c && c <= 'Z':
			return bonusCamel
		}
		return 0
	}
	// fits reports whether term[i:] occurs in text[j:] in order.
	fits := func(i, j int) bool {
		for ; i < len(term); i++ {
			for {
				if j >= len(text) {
					return false
				}
				j++
				if eq(text[j-1], term[i]) {
					break
				}
			}
		}
		return true
	}
	score, prev, pos := 0, -2, 0
	for i := 0; i < len(term); i++ {
		best, bestBonus := -1, -1
		for j := pos; j < len(text); j++ {
			if !eq(text[j], term[i]) {
				continue
			}
			b := bonus(j)
			if j == prev+1 && prev >= 0 {
				b = max(b, bonusConsecutive)
			}
			if best < 0 || b > bestBonus {
				best, bestBonus = j, b
			}
			if b >= bonusBoundary || j == prev+1 || !fits(i+1, j+1) {
				break
			}
		}
		score += scoreMatch + bestBonus
		if i == 0 && best == 0 {
			score += bonusFirstChar
		}
		if prev >= 0 {
			score -= gapPenalty(best - prev - 1)
		}
		prev, pos = best, best+1
	}
	return score - min(len(text)/16, 8)
}

// scoreTerm scores a term known to match text.
func scoreTerm(term, text string, fold bool) (int, bool) {
	// Greedy scoring from each possible start is quadratic; instead score
	// one forward pass that prefers boundary positions: for each term
	// rune, take the next occurrence, but jump to a later boundary
	// occurrence if one exists before the next term rune is needed.
	score := 0
	prevMatch := -2
	pos := 0
	runes := []rune(term)
	for i, r := range runes {
		best := -1
		bestBonus := -1
		for j := pos; j < len(text); {
			c, size := utf8.DecodeRuneInString(text[j:])
			if equalRune(c, r, fold) {
				b := boundaryBonus(text, j)
				if j == prevMatch+1 && prevMatch >= 0 {
					b = max(b, bonusConsecutive)
				}
				if best < 0 || b > bestBonus {
					best, bestBonus = j, b
				}
				if b >= bonusBoundary || j == prevMatch+1 {
					break
				}
				// Only look ahead while the rest of the term still fits.
				if !restFits(runes[i+1:], text[j+size:], fold) {
					break
				}
			}
			j += size
		}
		if best < 0 {
			return 0, false
		}
		score += scoreMatch + bestBonus
		if i == 0 && best == 0 {
			score += bonusFirstChar
		}
		if prevMatch >= 0 {
			score -= gapPenalty(best - prevMatch - 1)
		}
		prevMatch = best
		_, size := utf8.DecodeRuneInString(text[best:])
		pos = best + size
	}
	// Shorter texts rank higher among equal matches.
	score -= min(len(text)/16, 8)
	return score, true
}

func restFits(rest []rune, text string, fold bool) bool {
	i := 0
	for _, r := range rest {
		found := false
		for i < len(text) {
			c, size := utf8.DecodeRuneInString(text[i:])
			i += size
			if equalRune(c, r, fold) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func boundaryBonus(text string, i int) int {
	if i == 0 {
		return bonusBoundary
	}
	prev, _ := utf8.DecodeLastRuneInString(text[:i])
	cur, _ := utf8.DecodeRuneInString(text[i:])
	switch {
	case prev == '/' || prev == '_' || prev == '-' || prev == '.' || prev == ' ' || prev == '\\' || prev == ':':
		return bonusBoundary
	case unicode.IsLower(prev) && unicode.IsUpper(cur):
		return bonusCamel
	}
	return 0
}

func equalRune(a, b rune, fold bool) bool {
	if a == b {
		return true
	}
	if !fold {
		return false
	}
	if a < utf8.RuneSelf && b < utf8.RuneSelf {
		if 'A' <= a && a <= 'Z' {
			a += 'a' - 'A'
		}
		return a == b
	}
	return unicode.ToLower(a) == unicode.ToLower(b)
}

func hasUpper(s string) bool {
	for _, r := range s {
		if unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

// match is a scored item.
type match struct {
	item  int
	score int
}

// fuzzyFilter returns the indexes of items matching query, best first;
// ties keep item order. An empty query keeps all items in order. Large
// lists are matched in parallel.
func fuzzyFilter(query string, items []ListItem) []match {
	return fuzzyFilterIn(query, items, nil, nil)
}

// charMask is a set of the characters of s: a bit per ASCII letter
// (case folded), digit and a few groups of others; bit 63 for non-ASCII,
// which disables rejection (Unicode case folding can match across).
func charMask(s string) uint64 {
	var m uint64
	for i := 0; i < len(s); i++ {
		m |= 1 << charBit(s[i])
	}
	return m
}

func charBit(c byte) uint {
	switch {
	case c >= 0x80:
		return 63
	case 'a' <= c && c <= 'z':
		return uint(c - 'a')
	case 'A' <= c && c <= 'Z':
		return uint(c - 'A')
	case '0' <= c && c <= '9':
		return 26 + uint(c-'0')
	}
	return 36 + uint(c)%27
}

// fuzzyFilterIn is fuzzyFilter with the items' charMasks (or nil; zero
// entries are filled in as items are tested), and
// among (or nil for all) the indices that can match: the matches of a
// query this one extends.
func fuzzyFilterIn(query string, items []ListItem, masks []uint64, among []int) []match {
	if strings.TrimSpace(query) == "" {
		out := make([]match, len(items))
		for i := range items {
			out[i] = match{i, 0}
		}
		return out
	}
	terms := strings.Fields(query)
	qmask := charMask(strings.Join(terms, "")) &^ (1 << 63)
	n := len(items)
	if among != nil {
		n = len(among)
	}
	const chunk = 8192
	parts := make([][]match, (n+chunk-1)/chunk)
	var wg sync.WaitGroup
	for p := range parts {
		lo, hi := p*chunk, min((p+1)*chunk, n)
		work := func() {
			out := make([]match, 0, (hi-lo)/4)
			for k := lo; k < hi; k++ {
				i := k
				if among != nil {
					i = among[k]
				}
				if masks != nil {
					if masks[i] == 0 { // not made yet (or an empty text)
						masks[i] = charMask(items[i].Text)
					}
					if masks[i]&qmask != qmask && masks[i]&(1<<63) == 0 {
						continue
					}
				}
				if s, ok := matchTerms(terms, items[i].Text); ok {
					out = append(out, match{i, s})
				}
			}
			parts[p] = out
		}
		if len(parts) == 1 {
			work()
		} else {
			wg.Go(work)
		}
	}
	wg.Wait()
	total := 0
	for _, p := range parts {
		total += len(p)
	}
	out := make([]match, 0, total)
	for _, p := range parts {
		out = append(out, p...)
	}
	slices.SortFunc(out, func(a, b match) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.item, b.item)
	})
	return out
}
