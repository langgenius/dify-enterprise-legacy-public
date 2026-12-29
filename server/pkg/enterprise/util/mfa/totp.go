package mfa

import (
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

const (
	MFA_DIGITS    = otp.DigitsSix
	MFA_PERIOD    = 30
	MFA_ALGORITHM = otp.AlgorithmSHA1
)

func GenerateTOPTKeyForUser(username string, issuer string) (*otp.Key, error) {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      issuer,
		AccountName: username,
		Algorithm:   MFA_ALGORITHM,
		Digits:      MFA_DIGITS,
		Period:      MFA_PERIOD,
	})
	if err != nil {
		return nil, err
	}
	return key, nil
}

func VerifyTOPTSecret(secret string, code string) bool {
	opts := totp.ValidateOpts{
		Period:    MFA_PERIOD,
		Digits:    MFA_DIGITS,
		Algorithm: MFA_ALGORITHM,
		Skew:      1, // 1 step in each direction
	}

	res, err := totp.ValidateCustom(code, secret, time.Now(), opts)
	if err != nil {
		return false
	}
	return res
}
