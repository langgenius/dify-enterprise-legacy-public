package sysconf

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

func GetOrDefault[T any](ctx context.Context, repo SysConfigRepo, key ConfigKey[T]) (*T, error) {
	value, err := repo.FindByKey(ctx, key.Key())
	ret := key.Default()
	if err != nil {
		if data.IsNotFound(err) {
			return &ret, nil
		}
		return nil, err
	}
	value, err = decryptIfNecessary(value, key)
	if err != nil {
		return nil, err
	}
	return typed[T](value)
}

func Get[T any](ctx context.Context, repo SysConfigRepo, key ConfigKey[T]) (*T, error) {
	value, err := repo.FindByKey(ctx, key.Key())

	if err != nil {
		return nil, err
	}
	value, err = decryptIfNecessary(value, key)
	if err != nil {
		return nil, err
	}
	ret, err := typed[T](value)
	if err != nil {
		return nil, err
	}
	return ret, nil
}

// Set value without user ID. Used when no user is available, e.g. in background tasks.
// it's recommended to use SetWithUserId whenever possible.
func Set[T any](ctx context.Context, repo SysConfigRepo, key ConfigKey[T], value *T) error {
	return SetWithUserId(ctx, repo, key, value, uuid.Nil.String())
}

func SetWithUserId[T any](ctx context.Context, repo SysConfigRepo, key ConfigKey[T], value *T, userID string) error {
	untypedValue, err := untyped(value)
	if err != nil {
		return err
	}
	untypedValue, err = encryptIfNecessary(untypedValue, key)
	if err != nil {
		return err
	}
	return data.WithTx(ctx, repo, func(ctx context.Context, txRepo SysConfigRepo) error {
		return txRepo.SetValue(ctx, key.Key(), untypedValue, userID)
	})
}

func LastUpdateAt[T any](ctx context.Context, repo SysConfigRepo, key ConfigKey[T]) (time.Time, error) {
	lastUpdateAt, err := repo.GetLastUpdateAt(ctx, key.Key())
	if err != nil {
		if data.IsNotFound(err) {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	return lastUpdateAt, nil
}

func Delete[T any](ctx context.Context, repo SysConfigRepo, key ConfigKey[T]) error {
	return data.WithTx(ctx, repo, func(ctx context.Context, txRepo SysConfigRepo) error {
		return txRepo.DeleteByKey(ctx, key.Key())
	})
}

// GetEncryptedOtelExporterEndpointKey returns an encrypted key for OTEL_EXPORTER_ENDPOINT
// using the GLOBAL_TENANT_KEY_PAIR for encryption/decryption
func getEncryptedOtelExporterEndpointKey(ctx context.Context, repo SysConfigRepo) (EncryptedKey[OtelConfig], error) {
	// Get the global tenant key pair
	keyPair, err := Get(ctx, repo, GLOBAL_TENANT_KEY_PAIR)
	if err != nil {
		return nil, err
	}

	// Create encrypted key using the key pair
	return AsEncryptedKey(OTEL_EXPORTER_ENDPOINT, KeyPair{
		PublicKey:  keyPair.PublicKey,
		PrivateKey: keyPair.PrivateKey,
	}), nil
}

// GetOrDefaultOtelExporterEndpoint retrieves the OTEL_EXPORTER_ENDPOINT with decryption or returns default
func GetOrDefaultOtelExporterEndpoint(ctx context.Context, repo SysConfigRepo) (*OtelConfig, error) {
	encryptedKey, err := getEncryptedOtelExporterEndpointKey(ctx, repo)
	var cfg *OtelConfig
	if err != nil {
		// If the key pair doesn't exist, fall back to non-encrypted access
		if data.IsNotFound(err) {
			cfg, err = GetOrDefault(ctx, repo, OTEL_EXPORTER_ENDPOINT)
		} else {
			return nil, err
		}
	} else {
		cfg, err = GetOrDefault(ctx, repo, encryptedKey)
	}
	if err != nil {
		return nil, err
	}
	migrateLegacyEndpointSchemes(cfg)
	return cfg, nil
}

// SetOtelExporterEndpoint stores the OTEL_EXPORTER_ENDPOINT with encryption
func SetOtelExporterEndpoint(ctx context.Context, repo SysConfigRepo, value *OtelConfig) error {
	encryptedKey, err := getEncryptedOtelExporterEndpointKey(ctx, repo)
	if err != nil {
		// If the key pair doesn't exist, fall back to non-encrypted storage
		if data.IsNotFound(err) {
			return Set(ctx, repo, OTEL_EXPORTER_ENDPOINT, value)
		}
		return err
	}
	return Set(ctx, repo, encryptedKey, value)
}

// if T is string, directly return the value
// otherwise, unmarshal the value into T
func typed[T any](value string) (*T, error) {
	switch any(new(T)).(type) {
	case *string:
		if result, ok := any(&value).(*T); ok {
			return result, nil
		}
		// shouldn't happen
		return nil, fmt.Errorf("failed to convert string value to target type")
	default:
		var ret T

		if value == "" || value == "{}" {
			return &ret, nil
		}

		err := json.Unmarshal([]byte(value), &ret)
		if err != nil {
			return nil, err
		}
		return &ret, nil
	}
}

func untyped[T any](t *T) (string, error) {
	switch any(t).(type) {
	case *string:
		return *any(t).(*string), nil
	default:
		data, err := json.Marshal(t)
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
}
