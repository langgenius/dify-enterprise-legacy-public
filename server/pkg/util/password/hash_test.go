package password

import "testing"

func TestHashWithPolicyAndVerify(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(100 + i)
	}
	policy := Policy{MinLength: 8}

	plain := "Password123!"
	res, err := HashWithPolicy(plain, policy, key)
	if err != nil {
		t.Fatalf("hash with policy failed: %v", err)
	}
	if res.HashBase64 == "" || res.SaltBase64 == "" || res.Ciphertext == "" {
		t.Fatalf("unexpected hash result: %+v", res)
	}

	ok, err := VerifyPassword(res.SaltBase64, res.HashBase64, plain)
	if err != nil {
		t.Fatalf("verify password error: %v", err)
	}
	if !ok {
		t.Fatalf("password verification failed")
	}

	ok, err = VerifyPassword(res.SaltBase64, res.HashBase64, "other")
	if err != nil {
		t.Fatalf("verify password error: %v", err)
	}
	if ok {
		t.Fatalf("expected verification to fail for wrong password")
	}
}
