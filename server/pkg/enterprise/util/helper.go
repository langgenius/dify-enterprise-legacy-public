package util

import (
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

func DerefTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func DerefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TimestampOrNil(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
