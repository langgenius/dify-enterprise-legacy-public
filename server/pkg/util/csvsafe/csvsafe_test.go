package csvsafe

import "testing"

func TestSanitize(t *testing.T) {
	cases := []struct {
		in  string
		out string
	}{
		{"", ""},
		{"normal", "normal"},
		{"=1+1", "'=1+1"},
		{"+foo", "'+foo"},
		{"-bar", "'-bar"},
		{"@cmd", "'@cmd"},
		{"  =SUM(A1:A2)", "'  =SUM(A1:A2)"},
		{"\t+1", "'\t+1"},
		{"'already safe", "'already safe"},
		{" { \"k\": \"v\" } ", " { \"k\": \"v\" } "},
	}

	s := New()
	for i, c := range cases {
		got := s.Sanitize(c.in)
		if got != c.out {
			t.Fatalf("case %d: expected %q, got %q", i, c.out, got)
		}
	}
}

func TestSanitizeSlice(t *testing.T) {
	s := New()
	in := []string{"normal", "=1+1", " foo", "@x", "-bar"}
	want := []string{"normal", "'=1+1", " foo", "'@x", "'-bar"}
	got := s.SanitizeSlice(in)
	if len(got) != len(want) {
		t.Fatalf("expected len %d, got %d", len(want), len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("index %d: expected %q, got %q", i, want[i], got[i])
		}
	}
}
