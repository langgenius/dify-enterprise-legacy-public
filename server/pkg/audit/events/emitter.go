package events

import (
	commonconf "github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/util/mq"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/redis/go-redis/v9"
)

// AuditEmitter pushes audit entries to MQ.
type AuditEmitter struct {
	producer *mq.Producer
}

// NewAuditEmitter wires the producer side of the audit MQ pipeline from the
// shared data.redis config. Used by Kratos services (enterprise produces,
// audit consumes via a separate consumer); Caddy gateway middleware that
// only has a DSN string keeps using mq.NewRedisMQ directly.
func NewAuditEmitter(r *commonconf.Redis, shardCount int) (*AuditEmitter, error) {
	client, err := redisutil.NewClientFromConf(r, false)
	if err != nil {
		return nil, err
	}
	return NewAuditEmitterWithClient(client, shardCount), nil
}

func NewAuditEmitterWithClient(client redis.UniversalClient, shardCount int) *AuditEmitter {
	producer := &mq.Producer{
		MQ:         mq.NewRedisMQWithClient(client),
		ShardCount: shardCount,
		Prefix:     AuditMqKey,
	}
	return &AuditEmitter{producer: producer}
}

func (e *AuditEmitter) Emit(entry *AuditEntryV1) error {
	if entry == nil {
		return nil
	}

	bytes, err := entry.Marshal()
	if err != nil {
		return err
	}
	return e.producer.Push(bytes)
}
