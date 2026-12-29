package biz

import (
	"strings"
	"testing"
)

func TestNewSnapshotRefValid(t *testing.T) {
	ref, err := NewSnapshotRef("tenant-1", "agent.2", "snap_3")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := ref.String(); got != "tenant-1/agent.2/snap_3" {
		t.Fatalf("String() = %q", got)
	}
}

func TestNewSnapshotRefRejectsUnsafeSegments(t *testing.T) {
	bad := [][3]string{
		{"..", "a", "b"},
		{".", "a", "b"},
		{"", "a", "b"},
		{"a", "-leading", "b"},
		{"a", ".leading", "b"},
		{"a", "b", "has space"},
		{"a", "b", "semi;colon"},
		{"a", "b", "slash/inside"},
		{"a", "b", strings.Repeat("x", 65)},
		{"a", "b", "unié"},
	}
	for _, tc := range bad {
		if _, err := NewSnapshotRef(tc[0], tc[1], tc[2]); err == nil {
			t.Fatalf("NewSnapshotRef(%q,%q,%q) accepted unsafe input", tc[0], tc[1], tc[2])
		}
	}
}

func TestParseSnapshotRef(t *testing.T) {
	ref, err := ParseSnapshotRef("t/a/s")
	if err != nil || ref.TenantID != "t" || ref.AgentID != "a" || ref.SnapshotID != "s" {
		t.Fatalf("ParseSnapshotRef = %+v, %v", ref, err)
	}
	for _, bad := range []string{"", "t/a", "t/a/s/extra", "t//s", "../a/s", "t/a/" + strings.Repeat("x", 65)} {
		if _, err := ParseSnapshotRef(bad); err == nil {
			t.Fatalf("ParseSnapshotRef(%q) accepted invalid ref", bad)
		}
	}
}

func TestArchiveKeyAndNamespace(t *testing.T) {
	ref := SnapshotRef{TenantID: "t", AgentID: "a", SnapshotID: "s"}
	if got := ref.Namespace("home-snapshots/"); got != "home-snapshots/t/a/s/" {
		t.Fatalf("Namespace = %q", got)
	}
	if got := ref.ArchiveKey("home-snapshots/"); got != "home-snapshots/t/a/s/home.tar.zst" {
		t.Fatalf("ArchiveKey = %q", got)
	}
}
