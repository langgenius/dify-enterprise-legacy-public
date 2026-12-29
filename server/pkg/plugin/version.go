package plugin

import (
	"strconv"
	"strings"
)

// CompareVersions compares two semantic version strings.
// Returns:
//
//	-1 if v1 < v2
//	 0 if v1 == v2
//	 1 if v1 > v2
//
// Supports versions like "1.2.3", "0.2.8", "1.0.0-beta", etc.
func CompareVersions(v1, v2 string) int {
	// Normalize versions by removing leading 'v' if present
	v1 = strings.TrimPrefix(v1, "v")
	v2 = strings.TrimPrefix(v2, "v")

	// Split by '-' to handle pre-release versions (e.g., "1.0.0-beta")
	parts1 := strings.Split(v1, "-")
	parts2 := strings.Split(v2, "-")

	// Compare main version parts
	result := compareMainVersionParts(parts1[0], parts2[0])
	if result != 0 {
		return result
	}

	// If main versions are equal, compare pre-release parts
	if len(parts1) == 1 && len(parts2) == 1 {
		return 0 // Both are release versions
	}
	if len(parts1) == 1 && len(parts2) > 1 {
		return 1 // v1 is release, v2 is pre-release (release > pre-release)
	}
	if len(parts1) > 1 && len(parts2) == 1 {
		return -1 // v1 is pre-release, v2 is release (pre-release < release)
	}

	// Both have pre-release parts, compare them lexicographically
	if parts1[1] < parts2[1] {
		return -1
	} else if parts1[1] > parts2[1] {
		return 1
	}
	return 0
}

// compareMainVersionParts compares the main version parts (e.g., "1.2.3" vs "1.3.0")
func compareMainVersionParts(v1, v2 string) int {
	parts1 := strings.Split(v1, ".")
	parts2 := strings.Split(v2, ".")

	// Pad the shorter version with zeros
	maxLen := max(len(parts2), len(parts1))

	for i := 0; i < maxLen; i++ {
		var num1, num2 int
		var err1, err2 error

		if i < len(parts1) {
			num1, err1 = strconv.Atoi(parts1[i])
		}
		if i < len(parts2) {
			num2, err2 = strconv.Atoi(parts2[i])
		}

		// If either part is not a valid number, treat as 0
		if err1 != nil {
			num1 = 0
		}
		if err2 != nil {
			num2 = 0
		}

		if num1 < num2 {
			return -1
		} else if num1 > num2 {
			return 1
		}
	}

	return 0
}

// FindLatestVersion finds the latest version from a slice of version strings
func FindLatestVersion(versions []string) string {
	if len(versions) == 0 {
		return ""
	}

	latest := versions[0]
	for i := 1; i < len(versions); i++ {
		if CompareVersions(versions[i], latest) > 0 {
			latest = versions[i]
		}
	}

	return latest
}
