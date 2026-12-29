package password

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

const (
	// MaxRepeatedChars is the threshold for consecutive identical characters.
	MaxRepeatedChars = 3
	// MaxSequentialChars is the threshold for consecutive sequential characters.
	MaxSequentialChars = 3
	// AllowedSpecialChars defines the set of valid special characters for passwords.
	// Must match the special characters defined in generator.go.
	AllowedSpecialChars = "!@#$%^&*()-_+=[]{}|;:,.?/"
)

// Policy describes password complexity rules.
type Policy struct {
	MinLength        int
	RequireDigit     bool
	RequireLower     bool
	RequireUpper     bool
	RequireSpecial   bool
	ForbidRepeated   bool
	ForbidSequential bool
}

// ViolationCode categorises validation failures.
type ViolationCode int

// ViolationCode definitions.
const (
	ViolationTooShort ViolationCode = iota + 1
	ViolationMissingDigit
	ViolationMissingLower
	ViolationMissingUpper
	ViolationMissingSpecial
	ViolationTooManyRepeated
	ViolationSequential
	ViolationSameAsLast
	ViolationWeakPassword
)

// Metrics summarises password characteristics and is persisted (after encryption).
type Metrics struct {
	Length       int  `json:"len"`
	HasUpper     bool `json:"has_upper"`
	HasLower     bool `json:"has_lower"`
	HasDigit     bool `json:"has_digit"`
	HasSpecial   bool `json:"has_special"`
	MaxRepeatRun int  `json:"max_repeat_run,omitempty"`
	MaxSeqIncRun int  `json:"max_seq_inc_run,omitempty"`
	HasRepeatGE3 bool `json:"has_repeat_ge_3"`
	HasSeqIncGE3 bool `json:"has_seq_inc_ge_3"`
}

// Validate checks whether the given password satisfies the supplied policy.
func Validate(p Policy, password string) error {
	metrics := ComputeMetrics(password)

	if p.RequireDigit && !metrics.HasDigit {
		return errors2.ErrorPasswordMissingDigit
	}
	if p.RequireLower && !metrics.HasLower {
		return errors2.ErrorPasswordMissingLower
	}
	if p.RequireUpper && !metrics.HasUpper {
		return errors2.ErrorPasswordMissingUpper
	}
	if p.RequireSpecial && !metrics.HasSpecial {
		return errors2.ErrorPasswordMissingSpecial
	}
	if p.MinLength > 0 && metrics.Length < p.MinLength {
		return errors2.ErrorPasswordTooShort
	}
	if p.ForbidRepeated && metrics.MaxRepeatRun >= MaxRepeatedChars {
		return errors2.ErrorPasswordTooManyRepeated
	}
	if p.ForbidSequential && metrics.MaxSeqIncRun >= MaxSequentialChars {
		return errors2.ErrorPasswordSequential
	}

	return nil
}

// ComputeMetrics analyses the password composition.
func ComputeMetrics(password string) Metrics {
	var metrics Metrics
	metrics.Length = utf8.RuneCountInString(password)

	var (
		lastRune     rune
		hasLast      bool
		repeatRun    = 1
		seqIncRun    = 1
		maxRepeatRun = 1
		maxSeqIncRun = 1
	)

	for _, r := range password {
		switch {
		case unicode.IsDigit(r):
			metrics.HasDigit = true
		case unicode.IsLower(r):
			metrics.HasLower = true
		case unicode.IsUpper(r):
			metrics.HasUpper = true
		default:
			// Only count as special if it's in the allowed special character set
			if strings.ContainsRune(AllowedSpecialChars, r) {
				metrics.HasSpecial = true
			}
		}

		if hasLast {
			if r == lastRune {
				repeatRun++
			} else {
				repeatRun = 1
			}
			if repeatRun > maxRepeatRun {
				maxRepeatRun = repeatRun
			}

			if r == lastRune+1 {
				seqIncRun++
			} else {
				seqIncRun = 1
			}
			if seqIncRun > maxSeqIncRun {
				maxSeqIncRun = seqIncRun
			}
		}
		lastRune = r
		hasLast = true
	}

	if !hasLast {
		maxRepeatRun = 0
		maxSeqIncRun = 0
	}

	metrics.MaxRepeatRun = maxRepeatRun
	metrics.MaxSeqIncRun = maxSeqIncRun
	metrics.HasRepeatGE3 = maxRepeatRun >= 3
	metrics.HasSeqIncGE3 = maxSeqIncRun >= 3
	return metrics
}

// MetricsMeetPolicy checks whether the pre-computed metrics satisfy the policy.
func MetricsMeetPolicy(metrics Metrics, p Policy) bool {
	if p.MinLength > 0 && metrics.Length < p.MinLength {
		return false
	}
	if p.RequireDigit && !metrics.HasDigit {
		return false
	}
	if p.RequireLower && !metrics.HasLower {
		return false
	}
	if p.RequireUpper && !metrics.HasUpper {
		return false
	}
	if p.RequireSpecial && !metrics.HasSpecial {
		return false
	}
	if p.ForbidRepeated && metrics.MaxRepeatRun >= MaxRepeatedChars {
		return false
	}
	if p.ForbidSequential && metrics.MaxSeqIncRun >= MaxSequentialChars {
		return false
	}
	return true
}

// EncryptPolicyJSON encrypts password policy JSON data using AES-256-GCM.
// Returns base64(nonce[12] + ciphertext + tag[16]).
// The key must be exactly 32 bytes for AES-256.
func EncryptPolicyJSON(jsonData []byte, key []byte) (string, error) {
	if len(key) != 32 {
		return "", errors.New("password: encryption key must be 32 bytes for AES-256")
	}

	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	aesgcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	ciphertext := aesgcm.Seal(nil, nonce, jsonData, nil)
	combined := append(nonce, ciphertext...)
	return base64.StdEncoding.EncodeToString(combined), nil
}

// DecryptPolicyJSON decrypts password policy JSON data encrypted with EncryptPolicyJSON.
// The key must be exactly 32 bytes for AES-256.
func DecryptPolicyJSON(cipherBase64 string, key []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, errors.New("password: decryption key must be 32 bytes for AES-256")
	}

	combined, err := base64.StdEncoding.DecodeString(cipherBase64)
	if err != nil {
		return nil, err
	}

	if len(combined) < 12 {
		return nil, errors.New("password: ciphertext too short")
	}

	nonce := combined[:12]
	ciphertext := combined[12:]

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	aesgcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	plaintext, err := aesgcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errors.New("password: failed to decrypt policy data")
	}

	return plaintext, nil
}
