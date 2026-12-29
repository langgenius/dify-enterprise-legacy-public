package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

const (
	// Redis key namespace dedicated to the OSS cold archive backend.
	// A future PVC backend will use the symmetric enterprise:sandbox:workspace-cold-pvc:* prefix.
	ossColdExpiryKeyPrefix         = "enterprise:sandbox:workspace-cold-oss:expiry:"
	ossColdIndexKeyPrefix          = "enterprise:sandbox:workspace-cold-oss:index:"
	ossColdExpiryLockKeyPrefix     = "enterprise:sandbox:workspace-cold-oss:lock:expiry:"
	ossColdOrphanCooldownKeyPrefix = "enterprise:sandbox:workspace-cold-oss:cooldown:orphan:"
)

// ColdSummary is the lightweight metadata cached in Redis for a suspended OSS
// cold archive. It serves low-frequency ListSandboxes(include_suspended=true)
// queries and is always rebuildable from the authoritative ColdManifest in OSS.
type ColdSummary struct {
	TenantID  string     `json:"tenant_id,omitempty"`
	Template  string     `json:"template"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// coldIndex maintains the rebuildable Redis expiry ZSET and summary Hash for
// the OSS cold archive backend. Every Redis command touches a single key so
// operations remain compatible with Redis Cluster without CROSSSLOT errors.
type coldIndex struct {
	rdb       goredis.UniversalClient
	namespace string
	keyPrefix string
	logger    *slog.Logger
}

func (i *coldIndex) scope() string {
	return i.namespace + ":" + i.keyPrefix
}

func (i *coldIndex) expiryKey() string {
	return ossColdExpiryKeyPrefix + i.scope()
}

func (i *coldIndex) summaryKey() string {
	return ossColdIndexKeyPrefix + i.scope()
}

func (i *coldIndex) expiryLockKey() string {
	return ossColdExpiryLockKeyPrefix + i.scope()
}

func (i *coldIndex) orphanCooldownKey() string {
	return ossColdOrphanCooldownKeyPrefix + i.scope()
}

// Upsert records or refreshes a sandbox's cold archive summary and expiry score.
func (i *coldIndex) Upsert(ctx context.Context, sandboxID string, summary ColdSummary) error {
	if i == nil || i.rdb == nil {
		return nil
	}
	payload, err := json.Marshal(summary)
	if err != nil {
		return fmt.Errorf("encode cold summary: %w", err)
	}
	if err := i.rdb.HSet(ctx, i.summaryKey(), sandboxID, payload).Err(); err != nil {
		return fmt.Errorf("update cold summary index: %w", err)
	}
	if summary.ExpiresAt != nil {
		if err := i.rdb.ZAdd(ctx, i.expiryKey(), goredis.Z{
			Score:  float64(summary.ExpiresAt.UnixMilli()),
			Member: sandboxID,
		}).Err(); err != nil {
			return fmt.Errorf("update cold expiry index: %w", err)
		}
	} else if err := i.rdb.ZRem(ctx, i.expiryKey(), sandboxID).Err(); err != nil {
		return fmt.Errorf("clear cold expiry index: %w", err)
	}
	return nil
}

// Remove deletes a sandbox from both the expiry ZSET and the summary Hash.
func (i *coldIndex) Remove(ctx context.Context, sandboxID string) error {
	if i == nil || i.rdb == nil {
		return nil
	}
	var errs []error
	if err := i.rdb.ZRem(ctx, i.expiryKey(), sandboxID).Err(); err != nil {
		errs = append(errs, fmt.Errorf("remove cold expiry index: %w", err))
	}
	if err := i.rdb.HDel(ctx, i.summaryKey(), sandboxID).Err(); err != nil {
		errs = append(errs, fmt.Errorf("remove cold summary index: %w", err))
	}
	return errors.Join(errs...)
}

// DueExpired returns up to limit sandbox IDs whose expiry score is <= now.
func (i *coldIndex) DueExpired(ctx context.Context, now time.Time, limit int64) ([]string, error) {
	if i == nil || i.rdb == nil {
		return nil, nil
	}
	return i.rdb.ZRangeByScore(ctx, i.expiryKey(), &goredis.ZRangeBy{
		Min:   "-inf",
		Max:   strconv.FormatInt(now.UnixMilli(), 10),
		Count: limit,
	}).Result()
}

// List returns all cached cold summaries. Malformed entries are logged and skipped
// so one corrupt record cannot break control-plane listing.
func (i *coldIndex) List(ctx context.Context) (map[string]ColdSummary, error) {
	if i == nil || i.rdb == nil {
		return nil, nil
	}
	raw, err := i.rdb.HGetAll(ctx, i.summaryKey()).Result()
	if err != nil {
		return nil, fmt.Errorf("read cold summary index: %w", err)
	}
	out := make(map[string]ColdSummary, len(raw))
	for id, val := range raw {
		var summary ColdSummary
		if err := json.Unmarshal([]byte(val), &summary); err != nil {
			if i.logger != nil {
				i.logger.Warn("ignoring malformed cold summary entry", "sandbox_id", id, "error", err)
			}
			continue
		}
		out[id] = summary
	}
	return out, nil
}

// NeedsBackfill performs a lightweight read-only check for whether the summary
// Hash or (when hasExpiry is true) the expiry ZSET is missing sandboxID, such
// as after a Redis restart or cache eviction.
func (i *coldIndex) NeedsBackfill(ctx context.Context, sandboxID string, hasExpiry bool) (bool, error) {
	if i == nil || i.rdb == nil {
		return false, nil
	}
	summaryExists, err := i.rdb.HExists(ctx, i.summaryKey(), sandboxID).Result()
	if err != nil {
		return false, err
	}
	if !summaryExists {
		return true, nil
	}
	if !hasExpiry {
		return false, nil
	}
	_, err = i.rdb.ZScore(ctx, i.expiryKey(), sandboxID).Result()
	if errors.Is(err, goredis.Nil) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, nil
}

// TryAcquireOrphanCooldown atomically gates cluster-wide low-frequency orphan
// sweeps and index reconciliations with a single SET NX PX cooldown key.
func (i *coldIndex) TryAcquireOrphanCooldown(ctx context.Context, interval time.Duration) (bool, error) {
	if i == nil || i.rdb == nil {
		return true, nil
	}
	if interval <= 0 {
		interval = DefaultColdOrphanSweepInterval
	}
	return i.rdb.SetNX(ctx, i.orphanCooldownKey(), "1", interval).Result()
}

func (uc *SandboxUsecase) ossColdIndex() *coldIndex {
	if uc.cold == nil || uc.inactivity == nil || uc.inactivity.rdb == nil {
		return nil
	}
	return &coldIndex{
		rdb:       uc.inactivity.rdb,
		namespace: uc.namespace,
		keyPrefix: uc.cold.keyPrefix,
		logger:    uc.logger,
	}
}
