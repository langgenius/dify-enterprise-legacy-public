package credentialregistry

import (
	"context"
	"fmt"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

const (
	CREDENTIAL_SET_KEY     = "enterprise:credentials"
	CREDENTIAL_LOCK_PREFIX = "enterprise:credential_modify_lock"
	BATCH_LOCK_KEY         = "enterprise:batch_operation_lock"
	LOCK_TIMEOUT           = time.Second * 30
)

type CredentialManager struct {
	KeyPrefix string
	redis     *redisutil.DifyRedis
}

func NewCredentialManager(redis *redisutil.DifyRedis) *CredentialManager {
	return &CredentialManager{
		KeyPrefix: CREDENTIAL_SET_KEY,
		redis:     redis,
	}
}

func (cm *CredentialManager) GetKey() string {
	return cm.KeyPrefix
}

func (cm *CredentialManager) SetCredential(ctx context.Context, credID string) error {
	if inProgress, err := cm.modificationInProgress(ctx, credID); err != nil {
		return fmt.Errorf("failed to check if modification is in progress: %v", err)
	} else if inProgress {
		return fmt.Errorf("credential %s is being modified by another process or batch operation is in progress", credID)
	}

	lockKey := cm.getCredentialLockKey(credID)
	lock := cm.redis.NewDistributedLock(lockKey, LOCK_TIMEOUT)
	err := lock.Lock(ctx)
	if err != nil {
		return fmt.Errorf("credential %s is being modified by another process", credID)
	}
	defer lock.Unlock(ctx)

	err = cm.redis.Client().SAdd(ctx, cm.GetKey(), credID).Err()
	if err != nil {
		return fmt.Errorf("failed to add credential: %v", err)
	}
	return nil
}

func (cm *CredentialManager) BatchSetCredentials(ctx context.Context, credIDs []string) error {
	if len(credIDs) == 0 {
		return nil
	}

	if inProgress, err := cm.anyIndividualCredentialLocked(ctx); err != nil {
		return fmt.Errorf("failed to check if any credential modification is in progress: %v", err)
	} else if inProgress {
		return fmt.Errorf("cannot start batch operation while individual credentials are being modified")
	}

	lock := cm.redis.NewDistributedLock(BATCH_LOCK_KEY, LOCK_TIMEOUT)
	err := lock.Lock(ctx)
	if err != nil {
		return fmt.Errorf("another batch operation is in progress")
	}
	defer lock.Unlock(ctx)

	interfaceSlice := make([]any, len(credIDs))
	for i, v := range credIDs {
		interfaceSlice[i] = v
	}
	err = cm.redis.Client().SAdd(ctx, cm.GetKey(), interfaceSlice...).Err()
	if err != nil {
		return fmt.Errorf("failed to add credentials: %v", err)
	}
	return nil
}

func (cm *CredentialManager) ClearAllCredentials(ctx context.Context) error {
	if inProgress, err := cm.anyIndividualCredentialLocked(ctx); err != nil {
		return fmt.Errorf("failed to check if any credential modification is in progress: %v", err)
	} else if inProgress {
		return fmt.Errorf("cannot clear all credentials while individual credentials are being modified")
	}

	lock := cm.redis.NewDistributedLock(BATCH_LOCK_KEY, LOCK_TIMEOUT)
	err := lock.Lock(ctx)
	if err != nil {
		return fmt.Errorf("another batch operation is in progress")
	}
	defer lock.Unlock(ctx)

	err = cm.redis.Client().Del(ctx, cm.GetKey()).Err()
	if err != nil {
		return fmt.Errorf("failed to clear all credentials: %v", err)
	}
	return nil
}

func (cm *CredentialManager) DeleteCredential(ctx context.Context, credID string) error {
	if inProgress, err := cm.modificationInProgress(ctx, credID); err != nil {
		return fmt.Errorf("failed to check if modification is in progress: %v", err)
	} else if inProgress {
		return fmt.Errorf("credential %s is being modified by another process or batch operation is in progress", credID)
	}

	lockKey := cm.getCredentialLockKey(credID)
	lock := cm.redis.NewDistributedLock(lockKey, LOCK_TIMEOUT)
	err := lock.Lock(ctx)
	if err != nil {
		return fmt.Errorf("credential %s is being modified by another process", credID)
	}
	defer lock.Unlock(ctx)

	err = cm.redis.Client().SRem(ctx, cm.GetKey(), credID).Err()
	if err != nil {
		return fmt.Errorf("failed to delete credential: %v", err)
	}
	return nil
}

func (cm *CredentialManager) IsCredentialExists(ctx context.Context, credID string) (bool, error) {
	yes, err := cm.redis.Client().SIsMember(ctx, cm.GetKey(), credID).Result()
	if err != nil {
		return false, fmt.Errorf("failed to check if credential exists: %v", err)
	}
	return yes, nil
}

func (cm *CredentialManager) BatchIsCredentialExists(ctx context.Context, credIDs []string) (map[string]bool, error) {
	if len(credIDs) == 0 {
		return make(map[string]bool), nil
	}

	results := make(map[string]bool, len(credIDs))
	for _, credID := range credIDs {
		exists, err := cm.redis.Client().SIsMember(ctx, cm.GetKey(), credID).Result()
		if err != nil {
			return nil, fmt.Errorf("failed to check if credential %s exists: %v", credID, err)
		}
		results[credID] = exists
	}
	return results, nil
}

func (cm *CredentialManager) getCredentialLockKey(id string) string {
	return fmt.Sprintf("%s:%s", CREDENTIAL_LOCK_PREFIX, id)
}

func (cm *CredentialManager) modificationInProgress(ctx context.Context, credID string) (bool, error) {
	yes, err := cm.redis.Client().Exists(ctx, BATCH_LOCK_KEY).Result()
	if err != nil {
		return false, fmt.Errorf("failed to check if batch operation is in progress: %v", err)
	}
	if yes > 0 {
		return true, nil
	}

	if credID != "" {
		yes, err := cm.redis.Client().Exists(ctx, cm.getCredentialLockKey(credID)).Result()
		if err != nil {
			return false, fmt.Errorf("failed to check if specific credential is locked: %v", err)
		}
		if yes > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (cm *CredentialManager) anyIndividualCredentialLocked(ctx context.Context) (bool, error) {
	keys, err := cm.redis.Client().Keys(ctx, CREDENTIAL_LOCK_PREFIX+":*").Result()
	if err != nil {
		return false, fmt.Errorf("failed to check for credential locks: %v", err)
	}

	return len(keys) > 0, nil
}
