package account

import (
	"strings"
	"unicode"
)

const (
	capitalIWithDot = 'İ'
	capitalSigma    = 'Σ'
	smallSigma      = 'σ'
	finalSmallSigma = 'ς'
)

// wordInnerPunctuation holds the Word_Break MidLetter, MidNumLet and Single_Quote runes, which
// Unicode counts as case-ignorable alongside the categories checked in isCaseIgnorable.
var wordInnerPunctuation = map[rune]bool{
	'\'': true, '.': true, ':': true, '·': true, '·': true, '״': true,
	'‘': true, '’': true, '․': true, '‧': true, '︓': true,
	'﹒': true, '﹕': true, '＇': true, '．': true, '：': true,
}

// pythonLower lowercases s the way Python's str.lower does, which is how Dify core lowercases
// account emails. strings.ToLower skips two full Unicode mappings: U+0130 becomes "i̇", and a
// word-final capital sigma becomes "ς".
func pythonLower(s string) string {
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range runes {
		switch r {
		case capitalIWithDot:
			b.WriteString("i̇")
		case capitalSigma:
			if isFinalSigma(runes, i) {
				b.WriteRune(finalSmallSigma)
			} else {
				b.WriteRune(smallSigma)
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func isFinalSigma(runes []rune, i int) bool {
	return nextCasedRune(runes, i, -1) && !nextCasedRune(runes, i, 1)
}

// nextCasedRune reports whether the first rune after i in direction step, skipping
// case-ignorable runes, is cased.
func nextCasedRune(runes []rune, i, step int) bool {
	for j := i + step; j >= 0 && j < len(runes); j += step {
		if isCaseIgnorable(runes[j]) {
			continue
		}
		return isCased(runes[j])
	}
	return false
}

// isCased matches Unicode's Cased property, which also covers Other_Uppercase and
// Other_Lowercase letters such as Roman numerals.
func isCased(r rune) bool {
	return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Other_Uppercase, unicode.Other_Lowercase)
}

func isCaseIgnorable(r rune) bool {
	return wordInnerPunctuation[r] || unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}
