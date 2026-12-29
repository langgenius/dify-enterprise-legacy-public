package csvsafe

import "strings"

// Sanitizer provides methods to neutralize CSV formula injection vectors.
type Sanitizer struct{}

// New returns a new Sanitizer.
func New() Sanitizer { return Sanitizer{} }

// Sanitize prefixes a leading quote to values whose first non-whitespace
// character is one of =, +, -, or @ to prevent spreadsheet formula execution.
func (Sanitizer) Sanitize(s string) string {
	if s == "" {
		return s
	}
	if strings.HasPrefix(s, "'") {
		return s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed == "" {
		return s
	}
	switch trimmed[0] {
	case '=', '+', '-', '@':
		return "'" + s
	}
	return s
}

// SanitizeSlice returns a new slice with each field sanitized using Sanitize.
func (s Sanitizer) SanitizeSlice(fields []string) []string {
	if len(fields) == 0 {
		return fields
	}
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = s.Sanitize(f)
	}
	return out
}
