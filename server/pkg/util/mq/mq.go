package mq

type MQClient interface {
	Publish(topic string, msg []byte) error
	Consume(topic string, maxCount int) ([][]byte, error)
	Close() error
}
