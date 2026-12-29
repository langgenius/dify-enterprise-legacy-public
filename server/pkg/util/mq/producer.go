package mq

import (
	"fmt"
)

type Producer struct {
	MQ         MQClient
	ShardCount int
	Prefix     string
}

func (p *Producer) Push(msg []byte) error {
	shardKey := fmt.Sprintf("%s:%d", p.Prefix, hash(msg)%p.ShardCount)
	return p.MQ.Publish(shardKey, msg)
}

func hash(msg []byte) int {
	h := 0
	for _, b := range msg {
		h = int(b) + ((h << 5) - h)
	}
	if h < 0 {
		h = -h
	}
	return h
}
