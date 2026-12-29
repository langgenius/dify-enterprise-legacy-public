package data

import "time"

func persistedTime(value time.Time) time.Time {
	return value.UTC().Truncate(time.Microsecond)
}
