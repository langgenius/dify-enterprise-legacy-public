package data

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/systemsettings"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/password"
)

type passwordPolicyRepo struct {
	data   *Data
	logger *slog.Logger
	conf   *conf.Server
}

func NewPasswordPolicyRepo(data *Data, logger *slog.Logger, c *conf.Server) biz.PasswordPolicyRepo {
	return &passwordPolicyRepo{
		data:   data,
		logger: logger,
		conf:   c,
	}
}

// GetEncryptionKey returns the 32-byte AES-256 key for encrypting/decrypting policy JSON.
// The key is decoded from base64 string (44 base64 characters = 32 bytes).
func (r *passwordPolicyRepo) GetEncryptionKey() []byte {
	base64Key := r.conf.Enterprise.PasswordEncryptionKey
	if base64Key == "" {
		return nil
	}

	// Decode base64 string to bytes
	key, err := base64.StdEncoding.DecodeString(base64Key)
	if err != nil {
		r.logger.Warn("failed to decode password encryption key from base64", "error", err)
		return nil
	}

	if len(key) != 32 {
		r.logger.Warn("password encryption key must be 32 bytes (44 base64 characters)", "key_length", len(key))
		return nil
	}

	return key
}

func (r *passwordPolicyRepo) Get(ctx context.Context) (*biz.PasswordPolicy, error) {
	setting, err := r.data.enterpriseClient.SystemSettings.
		Query().
		Where(systemsettings.Key(sysconf.PASSWORD_POLICY.Key())).
		First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			policy := biz.DefaultPasswordPolicy()
			now := time.Now().UTC()
			policy.UpdatedAt = now
			policy.UpdatedBy = uuid.Nil.String()
			if err := r.create(ctx, policy); err != nil {
				return nil, err
			}
			return policy, nil
		}
		return nil, err
	}

	policy := biz.DefaultPasswordPolicy()
	var jsonData []byte

	// Try to decrypt if encryption key is available
	encryptionKey := r.GetEncryptionKey()
	if len(encryptionKey) == 32 {
		// Attempt decryption
		decrypted, err := password.DecryptPolicyJSON(setting.Value, encryptionKey)
		if err != nil {
			// Decryption failed, assume it's plaintext (backward compatibility)
			r.logger.Warn("failed to decrypt password policy, treating as plaintext", "error", err)
			jsonData = []byte(setting.Value)
		} else {
			jsonData = decrypted
		}
	} else {
		// No encryption key, treat as plaintext
		r.logger.Warn("password encryption key not configured, storing policy as plaintext")
		jsonData = []byte(setting.Value)
	}

	if err := json.Unmarshal(jsonData, policy); err != nil {
		return nil, err
	}
	policy.UpdatedAt = setting.UpdatedAt
	policy.UpdatedBy = setting.LastUpdatedBy.String()
	return policy, nil
}

func (r *passwordPolicyRepo) Upsert(ctx context.Context, policy *biz.PasswordPolicy) (*biz.PasswordPolicy, error) {
	policy.UpdatedAt = time.Now().UTC()
	if policy.UpdatedBy == "" {
		policy.UpdatedBy = uuid.Nil.String()
	}

	payloadBytes, err := json.Marshal(policy)
	if err != nil {
		return nil, err
	}

	// Encrypt the payload if encryption key is available
	var valueToStore string
	encryptionKey := r.GetEncryptionKey()
	if len(encryptionKey) == 32 {
		encrypted, err := password.EncryptPolicyJSON(payloadBytes, encryptionKey)
		if err != nil {
			r.logger.Error("failed to encrypt password policy", "error", err)
			return nil, err
		}
		valueToStore = encrypted
	} else {
		// No encryption key, store as plaintext
		r.logger.Warn("password encryption key not configured, storing policy as plaintext")
		valueToStore = string(payloadBytes)
	}

	updater, err := uuid.Parse(policy.UpdatedBy)
	if err != nil {
		updater = uuid.Nil
	}

	_, err = r.data.enterpriseClient.SystemSettings.
		Update().
		Where(systemsettings.Key(sysconf.PASSWORD_POLICY.Key())).
		SetValue(valueToStore).
		SetUpdatedAt(policy.UpdatedAt).
		SetLastUpdatedBy(updater).
		Save(ctx)

	if data.IsNotFound(err) {
		if err := r.createWithPayload(ctx, policy, valueToStore, updater); err != nil {
			return nil, err
		}
		return policy, nil
	}
	if err != nil {
		return nil, err
	}
	return policy, nil
}

func (r *passwordPolicyRepo) create(ctx context.Context, policy *biz.PasswordPolicy) error {
	payloadBytes, err := json.Marshal(policy)
	if err != nil {
		return err
	}

	// Encrypt the payload if encryption key is available
	var valueToStore string
	encryptionKey := r.GetEncryptionKey()
	if len(encryptionKey) == 32 {
		encrypted, err := password.EncryptPolicyJSON(payloadBytes, encryptionKey)
		if err != nil {
			r.logger.Error("failed to encrypt password policy", "error", err)
			return err
		}
		valueToStore = encrypted
	} else {
		// No encryption key, store as plaintext
		r.logger.Warn("password encryption key not configured, storing policy as plaintext")
		valueToStore = string(payloadBytes)
	}

	updater, err := uuid.Parse(policy.UpdatedBy)
	if err != nil {
		updater = uuid.Nil
	}
	return r.createWithPayload(ctx, policy, valueToStore, updater)
}

func (r *passwordPolicyRepo) createWithPayload(ctx context.Context, policy *biz.PasswordPolicy, payload string, updater uuid.UUID) error {
	_, err := r.data.enterpriseClient.SystemSettings.
		Create().
		SetKey(sysconf.PASSWORD_POLICY.Key()).
		SetValue(payload).
		SetLastUpdatedBy(updater).
		SetCreatedAt(policy.UpdatedAt).
		SetUpdatedAt(policy.UpdatedAt).
		Save(ctx)
	return err
}
