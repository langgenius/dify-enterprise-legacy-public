package events

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/bwmarrin/snowflake"
)

const (
	// AuditMqKey is the redis list prefix for audit logs.
	AuditMqKey = "enterprise:audit"
)

var (
	once           sync.Once
	snowflakeNode  *snowflake.Node
	snowflakeError error
)

func initSnowflake() {
	once.Do(func() {
		snowflakeNode, snowflakeError = snowflake.NewNode(1)
	})
}

// AuditKey represents the redis key for audit shards.
type AuditKey struct {
	Prefix string
	ID     string
}

func (a *AuditKey) String() string {
	return fmt.Sprintf("%s:%s", a.Prefix, a.ID)
}

func NewAuditKey() *AuditKey {
	initSnowflake()
	if snowflakeError != nil {
		panic(snowflakeError)
	}
	return &AuditKey{
		Prefix: AuditMqKey,
		ID:     snowflakeNode.Generate().String(),
	}
}

// AuditEntryV1 is the payload pushed into MQ.
type AuditEntryV1 struct {
	Method     string `json:"method"`
	Path       string `json:"path"`
	Query      string `json:"query"`
	Request    []byte `json:"request"`
	Response   []byte `json:"response"`
	StatusCode int    `json:"statusCode"`
	UserId     string `json:"userId"`
	UserName   string `json:"userName"`
	Timestamp  int64  `json:"timestamp"`
	ClientIP   string `json:"clientIp"`
}

func (a *AuditEntryV1) Marshal() ([]byte, error) {
	return json.Marshal(a)
}
