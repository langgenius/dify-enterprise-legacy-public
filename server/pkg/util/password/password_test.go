package password

import (
	"regexp"
	"testing"
)

func isValidPassword(password string) bool {
	// Regex patterns for letters and digits
	letterPattern := `[a-zA-Z]`
	digitPattern := `\d`

	// Compile the regexes
	hasLetter := regexp.MustCompile(letterPattern).MatchString(password)
	hasDigit := regexp.MustCompile(digitPattern).MatchString(password)

	// Check length and patterns
	return len(password) >= 8 && hasLetter && hasDigit
}

func TestIsValidPassword(t *testing.T) {
	for range 10 {
		// Use InitPassword to generate a random password
		password, _, _, err := InitPassword("")
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("Generated password: %s \n", password)
		if !isValidPassword(password) {
			t.Fatalf("Password %s is invalid", password)
		}
	}
}
