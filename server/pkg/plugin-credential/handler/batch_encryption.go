package handler

import (
	"context"

	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
)

// BatchEncryptionCache caches secret fields and decrypted args for batch operations.
// It is not safe for concurrent use.
type BatchEncryptionCache struct {
	secretFields map[string][]string
	decryptedArg map[string]map[string]any
}

func NewBatchEncryptionCache() *BatchEncryptionCache {
	return &BatchEncryptionCache{
		secretFields: make(map[string][]string),
		decryptedArg: make(map[string]map[string]any),
	}
}

func (c *BatchEncryptionCache) DecryptedArgs(ctx context.Context, ops TypeOps, helper *pc.EncryptionHelper, credential *pc.Credential) (map[string]any, []string, error) {
	credID := credential.ID

	secretFields, ok := c.secretFields[credID]
	if !ok {
		var err error
		secretFields, err = ops.GetSecretFields(ctx, credential)
		if err != nil {
			return nil, nil, err
		}
		c.secretFields[credID] = secretFields
	}

	decryptedArgs, ok := c.decryptedArg[credID]
	if !ok {
		var err error
		decryptedArgs, err = helper.DecryptArgs(ctx, credential.PluginArgs, secretFields, "")
		if err != nil {
			return nil, nil, err
		}
		c.decryptedArg[credID] = decryptedArgs
	}

	return decryptedArgs, secretFields, nil
}
