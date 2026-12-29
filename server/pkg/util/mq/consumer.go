package mq

import (
	"context"
	"fmt"
	"log"
	"time"
)

// ShardedConsumer periodically consumes from multiple Redis list shards.
type ShardedConsumer struct {
	MQ            MQClient
	ShardCount    int
	Prefix        string
	Threshold     int
	MaxWait       time.Duration
	Handle        func([]byte)
	CheckInterval time.Duration
}

func (sc *ShardedConsumer) Start() {
	for i := 0; i < sc.ShardCount; i++ {
		topic := fmt.Sprintf("%s:%d", sc.Prefix, i)
		go sc.watchShard(topic)
	}
}

func (sc *ShardedConsumer) watchShard(topic string) {
	lastConsume := time.Now()

	ticker := time.NewTicker(sc.CheckInterval)
	defer ticker.Stop()

	for range ticker.C {
		length, err := sc.getLen(topic)
		if err != nil {
			log.Printf("ERR: get len for %s: %v", topic, err)
			continue
		}

		if length >= sc.Threshold || time.Since(lastConsume) > sc.MaxWait {
			msgs, err := sc.MQ.Consume(topic, length)
			if err != nil {
				log.Printf("ERR: consume %s: %v", topic, err)
				continue
			}
			for _, msg := range msgs {
				sc.Handle(msg)
			}
			lastConsume = time.Now()
		}
	}
}

func (sc *ShardedConsumer) getLen(topic string) (int, error) {
	rdb, ok := sc.MQ.(*RedisMQ)
	if !ok {
		return 0, fmt.Errorf("not a RedisListMQ client")
	}
	n, err := rdb.client.LLen(context.Background(), topic).Result()
	return int(n), err
}
