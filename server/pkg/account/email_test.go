package account

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Cases mirror Dify core's api/tests/unit_tests/services/test_account_email.py.
func TestNormalizeEmail(t *testing.T) {
	cases := map[string]string{
		"User@Example.com":         "user@example.com",
		"User@GoogleMail.com":      "user@gmail.com",
		"user@gmail.com":           "user@gmail.com",
		"u.ser+tag@gmail.com":      "user@gmail.com",
		"u.ser+tag@googlemail.com": "user@gmail.com",
		"user+tag@example.com":     "user+tag@example.com",
		"u.ser+tag@example.org":    "u.ser+tag@example.org",
		"L231532@zju.edu.cn":       "l231532@zju.edu.cn",
		"no-at-sign":               "no-at-sign",
		"":                         "",
		"a@b@Gmail.com":            "a@b@gmail.com",
		"First.Last@":              "first.last@",
	}
	for email, expected := range cases {
		assert.Equal(t, expected, NormalizeEmail(email), email)
	}
}

func TestNormalizeEmailMicrosoftStripsTagsButKeepsDotsAndDomain(t *testing.T) {
	for _, domain := range []string{"outlook.com", "hotmail.com", "live.com", "msn.com"} {
		assert.Equal(t, "first.last@"+domain, NormalizeEmail("First.Last+tag+other@"+strings.ToUpper(domain)))
		assert.NotEqual(t, NormalizeEmail("first.last@"+domain), NormalizeEmail("firstlast@"+domain))
	}
}

func TestNormalizeEmailAppleMapsLegacyDomains(t *testing.T) {
	for _, domain := range []string{"icloud.com", "me.com", "mac.com"} {
		assert.Equal(t, "first.last@icloud.com", NormalizeEmail("First.Last+tag@"+strings.ToUpper(domain)))
		assert.NotEqual(t, NormalizeEmail("first.last@"+domain), NormalizeEmail("firstlast@"+domain))
	}
}

func TestNormalizeEmailProtonStripsTransparentCharsButKeepsDomain(t *testing.T) {
	for _, domain := range []string{"protonmail.com", "proton.me", "pm.me", "protonmail.ch"} {
		assert.Equal(t, "firstlastnametest@"+domain, NormalizeEmail("First.Last_Name-Test+tag+other@"+strings.ToUpper(domain)))
	}
}

func TestNormalizeEmailOtherDomainsKeepLocalPart(t *testing.T) {
	domains := []string{"yahoo.com", "yahoo.co.uk", "ymail.com", "mail.com", "example.com", "sub.gmail.com", "outlook.com.example.org"}
	for _, domain := range domains {
		assert.Equal(t, "first.last_name-test+tag@"+domain, NormalizeEmail("First.Last_Name-Test+tag@"+strings.ToUpper(domain)))
	}
}

func TestNormalizeEmailIsIdempotent(t *testing.T) {
	for _, email := range []string{"u.ser+tag@gmail.com", "u.ser+tag@outlook.com", "u.ser+tag@mac.com", "u.ser_name-tag+other@proton.me"} {
		normalized := NormalizeEmail(email)
		assert.Equal(t, normalized, NormalizeEmail(normalized), email)
	}
}

// testdata/account_email_vectors.json is shared byte-for-byte with Dify core's
// api/tests/unit_tests/services/account_email_vectors.json.
func TestNormalizeEmailSharedVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/account_email_vectors.json")
	require.NoError(t, err)
	var vectors []struct {
		Input    string `json:"input"`
		Expected string `json:"expected"`
	}
	require.NoError(t, json.Unmarshal(raw, &vectors))
	require.NotEmpty(t, vectors)
	for _, v := range vectors {
		assert.Equal(t, v.Expected, NormalizeEmail(v.Input), v.Input)
	}
}

// Expected values come from Python's str.lower.
func TestPythonLower(t *testing.T) {
	cases := map[string]string{
		"User@Example.COM": "user@example.com",
		"İstanbul":         "i̇stanbul",
		"ΟΔΟΣ":             "οδος",
		"Σ":                "σ",
		"ΣΑ":               "σα",
		"ΟΣ.Α":             "οσ.α",
		"ΟΣ'Α":             "οσ'α",
		"ΑΣ́":              "ας́",
		"ΑΣ-Β":             "ας-β",
		"ΑΣ1":              "ας1",
		"σ":                "σ",
		"ⅠΣ":               "ⅰς",
	}
	for in, want := range cases {
		assert.Equal(t, want, pythonLower(in), in)
	}
}
