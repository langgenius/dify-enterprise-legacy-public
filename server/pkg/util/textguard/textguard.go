// Package textguard validates and normalizes human-facing identifiers such as
// member names and email addresses, defending against Unicode homoglyph
// impersonation (e.g. Cyrillic "аdmіn" vs Latin "admin") and invisible
// character injection.
//
// Rather than maintaining an inherently-incomplete table of confusable
// characters, it applies two robust, well-defined rules:
//
//  1. Reject invisible / control / formatting characters (UTS #39 §5.3).
//  2. Reject strings that mix incompatible Unicode scripts, following the
//     UTS #39 "Highly Restrictive" profile. A single script is always allowed
//     (so pure Cyrillic or pure Greek names are fine), but mixing Latin with
//     another alphabetic script — the essence of a homoglyph attack — is not.
package textguard

import (
	"errors"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	// ErrEmpty is returned when the value is empty after trimming.
	ErrEmpty = errors.New("value is empty")
	// ErrInvisible is returned when the value contains invisible, control or
	// formatting characters.
	ErrInvisible = errors.New("value contains invisible or control characters")
	// ErrMixedScript is returned when the value mixes incompatible Unicode
	// scripts, a common homoglyph impersonation technique.
	ErrMixedScript = errors.New("value mixes incompatible unicode scripts")
	// ErrInvalidEmail is returned when the value is not a structurally valid
	// email address.
	ErrInvalidEmail = errors.New("invalid email format")
)

// allowedScriptCombos lists the sets of scripts that may legitimately co-occur
// in a single identifier, per the UTS #39 Highly Restrictive profile. Any set
// of resolved scripts must be a subset of one of these (a single script is
// always permitted and handled separately).
var allowedScriptCombos = []map[string]struct{}{
	{"Latin": {}, "Han": {}, "Hiragana": {}, "Katakana": {}}, // Japanese
	{"Latin": {}, "Han": {}, "Bopomofo": {}},                 // Chinese
	{"Latin": {}, "Han": {}, "Hangul": {}},                   // Korean
}

// NormalizeName normalizes and validates a display name. It applies NFC
// normalization, rejects invisible/control characters and rejects mixed-script
// values. The returned string is safe to persist.
func NormalizeName(name string) (string, error) {
	name = strings.TrimSpace(norm.NFC.String(name))
	if name == "" {
		return "", ErrEmpty
	}
	if err := verifyRunes(name); err != nil {
		return "", err
	}
	return name, nil
}

// NormalizeEmail normalizes and validates an email address. It applies NFC
// normalization, lower-cases the address, rejects invisible/control characters,
// rejects mixed-script values and verifies the basic local@domain structure.
func NormalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(norm.NFC.String(email)))
	if email == "" {
		return "", ErrEmpty
	}
	if err := verifyLatinOnly(email); err != nil {
		return "", err
	}
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" || strings.ContainsAny(local, " ") || strings.ContainsAny(domain, " ") {
		return "", ErrInvalidEmail
	}
	return email, nil
}

// verifyRunes rejects invisible characters and mixed scripts, allowing the
// UTS #39 Highly Restrictive CJK combinations.
func verifyRunes(s string) error {
	scripts := make(map[string]struct{})
	for _, r := range s {
		if isInvisible(r) {
			return ErrInvisible
		}
		// Common (digits, punctuation, spaces, @, .) and Inherited (combining
		// marks) characters are script-agnostic and do not constrain the script.
		if unicode.Is(unicode.Common, r) || unicode.Is(unicode.Inherited, r) {
			continue
		}
		scripts[scriptName(r)] = struct{}{}
	}
	if !scriptsCompatible(scripts) {
		return ErrMixedScript
	}
	return nil
}

// verifyLatinOnly rejects invisible characters and any non-Latin script.
// Email addresses should be Latin-only per RFC 5321/5322.
func verifyLatinOnly(s string) error {
	for _, r := range s {
		if isInvisible(r) {
			return ErrInvisible
		}
		if unicode.Is(unicode.Common, r) || unicode.Is(unicode.Inherited, r) {
			continue
		}
		if scriptName(r) != "Latin" {
			return ErrMixedScript
		}
	}
	return nil
}

// isInvisible reports whether r is a control, formatting, private-use,
// surrogate or non-standard whitespace character. These are stripped/rejected
// because they can hide or alter the visual appearance of an identifier.
func isInvisible(r rune) bool {
	if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs, unicode.Zl, unicode.Zp) {
		return true
	}
	// Reject any space separator other than the normal ASCII space (e.g.
	// no-break space U+00A0, which is otherwise visually indistinguishable).
	if r != ' ' && unicode.Is(unicode.Zs, r) {
		return true
	}
	return false
}

// scriptsCompatible reports whether the set of resolved scripts is allowed to
// co-occur. Zero or one script is always fine; multiple scripts must match one
// of the allowed CJK combinations.
func scriptsCompatible(scripts map[string]struct{}) bool {
	if len(scripts) <= 1 {
		return true
	}
	for _, combo := range allowedScriptCombos {
		if isSubset(scripts, combo) {
			return true
		}
	}
	return false
}

func isSubset(set, super map[string]struct{}) bool {
	for name := range set {
		if _, ok := super[name]; !ok {
			return false
		}
	}
	return true
}

// scriptName resolves the Unicode script name of r. Returns "Unknown" if the
// rune does not belong to any known script.
func scriptName(r rune) string {
	for name, table := range unicode.Scripts {
		if unicode.Is(table, r) {
			return name
		}
	}
	return "Unknown"
}
