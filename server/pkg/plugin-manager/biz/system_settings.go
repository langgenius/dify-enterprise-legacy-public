package biz

import (
	"time"
)

type SystemSettings struct {
	ID            string
	Key           string
	Value         string
	LastUpdatedBy string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
