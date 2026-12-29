package utils

import (
	"testing"
)

func TestCompareVersions(t *testing.T) {
	testCases := []struct {
		v1       string
		v2       string
		expected int
		name     string
	}{
		{"1.2.3", "1.2.4", -1, "patch version less"},
		{"1.2.4", "1.2.3", 1, "patch version greater"},
		{"1.2.3", "1.2.3", 0, "same version"},
		{"1.2.8", "1.1.9", 1, "minor version greater"},
		{"1.1.9", "1.2.8", -1, "minor version less"},
		{"2.0.0", "1.9.9", 1, "major version greater"},
		{"1.9.9", "2.0.0", -1, "major version less"},
		{"0.2.8", "0.2.7", 1, "example from requirement"},
		{"1.0.0", "1.0.0-beta", 1, "release greater than pre-release"},
		{"1.0.0-beta", "1.0.0", -1, "pre-release less than release"},
		{"1.0.0-alpha", "1.0.0-beta", -1, "pre-release alpha less than beta"},
		{"v1.2.3", "1.2.4", -1, "with v prefix"},
		{"1.2", "1.2.0", 0, "missing patch version"},
		{"1", "1.0.0", 0, "missing minor and patch version"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := CompareVersions(tc.v1, tc.v2)
			if result != tc.expected {
				t.Errorf("CompareVersions(%s, %s) = %d, expected %d", tc.v1, tc.v2, result, tc.expected)
			}
		})
	}
}

func TestFindLatestVersion(t *testing.T) {
	testCases := []struct {
		versions []string
		expected string
		name     string
	}{
		{
			versions: []string{"1.2.3", "1.2.4", "1.1.9", "2.0.0"},
			expected: "2.0.0",
			name:     "mixed versions",
		},
		{
			versions: []string{"0.2.8", "0.2.7", "0.1.0"},
			expected: "0.2.8",
			name:     "example from requirement",
		},
		{
			versions: []string{"1.0.0-beta", "1.0.0", "0.9.0"},
			expected: "1.0.0",
			name:     "with pre-release",
		},
		{
			versions: []string{},
			expected: "",
			name:     "empty slice",
		},
		{
			versions: []string{"1.0.0"},
			expected: "1.0.0",
			name:     "single version",
		},
		{
			versions: []string{"v1.2.3", "v1.2.4", "v1.1.9"},
			expected: "v1.2.4",
			name:     "with v prefix",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := FindLatestVersion(tc.versions)
			if result != tc.expected {
				t.Errorf("FindLatestVersion(%v) = %s, expected %s", tc.versions, result, tc.expected)
			}
		})
	}
}
