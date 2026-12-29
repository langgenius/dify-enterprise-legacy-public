package access

import "testing"

type enumContract struct {
	name   string
	values []string
	valid  func(string) bool
}

var enumContracts = []enumContract{
	{"Mode", Mode("").Values(), func(s string) bool { return Mode(s).Valid() }},
	{"SubjectType", SubjectType("").Values(), func(s string) bool { return SubjectType(s).Valid() }},
}

func TestEnumContract(t *testing.T) {
	for _, c := range enumContracts {
		if len(c.values) == 0 {
			t.Errorf("%s: Values() is empty", c.name)
			continue
		}
		seen := make(map[string]bool, len(c.values))
		for _, v := range c.values {
			if seen[v] {
				t.Errorf("%s: Values() has duplicate %q", c.name, v)
			}
			seen[v] = true
			if !c.valid(v) {
				t.Errorf("%s: Valid(%q) = false, want true (Valid/Values drift)", c.name, v)
			}
		}
		if c.valid("") {
			t.Errorf("%s: Valid(\"\") = true, want false", c.name)
		}
		if c.valid("__bogus__") {
			t.Errorf("%s: Valid(%q) = true, want false", c.name, "__bogus__")
		}
	}
}
