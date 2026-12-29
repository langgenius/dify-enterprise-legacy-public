package data

import (
	"context"
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/kms"
)

// globalTenantID is the empty tenant id that selects the enterprise-wide
// (global) key pair rather than a per-tenant one. appdeploy secret material is
// sealed under the deployment control plane's own key, not any single tenant's.
const globalTenantID = ""

type secretCipher struct {
	keys kms.KeyProvider
}

func NewCipher(keys kms.KeyProvider) biz.Cipher {
	return &secretCipher{keys: keys}
}

func (c *secretCipher) Encrypt(ctx context.Context, plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, nil
	}
	sealed, err := c.keys.Encrypt(ctx, globalTenantID, string(plaintext))
	if err != nil {
		return nil, fmt.Errorf("seal deployment secret: %w", err)
	}
	return []byte(sealed), nil
}

func (c *secretCipher) Decrypt(ctx context.Context, ciphertext []byte) ([]byte, error) {
	if len(ciphertext) == 0 {
		return nil, nil
	}
	plaintext, err := c.keys.Decrypt(ctx, globalTenantID, string(ciphertext))
	if err != nil {
		return nil, fmt.Errorf("unseal deployment secret: %w", err)
	}
	return []byte(plaintext), nil
}
