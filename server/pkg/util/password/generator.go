package password

import (
	"crypto/rand"
	"errors"
	"math/big"
)

var (
	digitRunes    = []rune("0123456789")
	lowerRunes    = []rune("abcdefghijklmnopqrstuvwxyz")
	upperRunes    = []rune("ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	specialRunes  = []rune("!@#$%^&*()-_+=[]{}|;:,.?/")
	fallbackRunes = []rune("abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789")
)

// GenerateString generates a password string satisfying policy without hashing.
func GenerateString(p Policy, length int) (string, error) {
	if length < 8 {
		length = 8
	}
	for range 50 {
		candidateRunes := buildCandidate(p, length)
		shuffleRunes(candidateRunes)
		candidate := string(candidateRunes)
		if err := Validate(p, candidate); err != nil {
			continue
		}
		return candidate, nil
	}
	return "", errors.New("password: unable to generate compliant password after multiple attempts, please try again later")
}

// GenerateCompliant creates a password string that satisfies the policy and returns its hash/metrics.
func GenerateCompliant(p Policy, key []byte, length int) (string, HashResult, error) {
	if length < p.MinLength {
		length = p.MinLength
	}
	if length < 1 {
		length = p.MinLength
	}
	if length < 8 {
		length = 8
	}

	candidate, err := GenerateString(p, length)
	if err != nil {
		return "", HashResult{}, err
	}
	hash, err := HashWithPolicy(candidate, p, key)
	if err != nil {
		return "", HashResult{}, err
	}
	return candidate, hash, nil
}

func buildCandidate(p Policy, length int) []rune {
	result := make([]rune, 0, length)
	pool := make([]rune, 0, len(lowerRunes)+len(upperRunes)+len(digitRunes)+len(specialRunes))

	// include categories in pool even if not mandatory to keep diversity
	pool = append(pool, lowerRunes...)
	pool = append(pool, upperRunes...)
	pool = append(pool, digitRunes...)
	pool = append(pool, specialRunes...)

	if p.RequireLower {
		result = append(result, randomRune(lowerRunes))
	}
	if p.RequireUpper {
		result = append(result, randomRune(upperRunes))
	}
	if p.RequireDigit {
		result = append(result, randomRune(digitRunes))
	}
	if p.RequireSpecial {
		result = append(result, randomRune(specialRunes))
	}

	// use fallback characters when there are no explicit requirements to avoid ambiguous glyphs
	if len(result) == 0 {
		result = append(result, randomRune(fallbackRunes))
	}

	for len(result) < length {
		result = append(result, randomRune(pool))
	}
	return result
}

func randomRune(source []rune) rune {
	nBig := big.NewInt(int64(len(source)))
	r, err := rand.Int(rand.Reader, nBig)
	if err != nil {
		// fallback: crypto/rand failure is exceptional, but return deterministic char to avoid panic
		return source[0]
	}
	return source[r.Int64()]
}

func shuffleRunes(runes []rune) {
	l := len(runes)
	for i := range l {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(l)))
		if err != nil {
			continue
		}
		j := int(jBig.Int64())
		runes[i], runes[j] = runes[j], runes[i]
	}
}
