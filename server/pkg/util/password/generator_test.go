package password

import "testing"

func TestGenerateString(t *testing.T) {
	policy := Policy{
		MinLength:      10,
		RequireDigit:   true,
		RequireLower:   true,
		RequireUpper:   true,
		RequireSpecial: true,
	}

	plain, err := GenerateString(policy, policy.MinLength)
	if err != nil {
		t.Fatalf("generate string failed: %v", err)
	}
	if len([]rune(plain)) < policy.MinLength {
		t.Fatalf("generated password too short: %s", plain)
	}
	if err := Validate(policy, plain); err != nil {
		t.Fatalf("generated password should meet policy: %s, error: %v", plain, err)
	}
}

func TestGenerateCompliant(t *testing.T) {
	policy := Policy{MinLength: 9, RequireDigit: true, RequireLower: true}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}

	plain, hash, err := GenerateCompliant(policy, key, policy.MinLength)
	if err != nil {
		t.Fatalf("generate compliant failed: %v", err)
	}
	if plain == "" || hash.HashBase64 == "" || hash.SaltBase64 == "" {
		t.Fatalf("generated hash result incomplete: %+v", hash)
	}
	if err := Validate(policy, plain); err != nil {
		t.Fatalf("generated password must satisfy policy, error: %v", err)
	}
}
