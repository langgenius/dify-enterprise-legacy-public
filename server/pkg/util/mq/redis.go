package mq

import (
	"context"

	"github.com/redis/go-redis/v9"
)

type RedisMQ struct {
	client redis.UniversalClient
}

func NewRedisMQWithClient(client redis.UniversalClient) *RedisMQ {
	if client == nil {
		return nil
	}
	return &RedisMQ{client: client}
}

func (mq *RedisMQ) GetClient() redis.UniversalClient {
	return mq.client
}

func (mq *RedisMQ) Publish(topic string, msg []byte) error {
	return mq.client.LPush(context.Background(), topic, msg).Err()
}

func (mq *RedisMQ) Consume(topic string, maxCount int) ([][]byte, error) {
	ctx := context.Background()
	var results [][]byte

	for range maxCount {
		msg, err := mq.client.RPop(ctx, topic).Bytes()
		if err == redis.Nil {
			break
		} else if err != nil {
			return nil, err
		}
		results = append(results, msg)
	}
	return results, nil
}

func (mq *RedisMQ) Close() error {
	return mq.client.Close()
}
