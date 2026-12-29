package time

import (
	"strconv"
	"strings"
	"time"
)

func MsToTime(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

func MsStrToTime(msStr string) (time.Time, error) {
	if msStr == "" {
		return time.Time{}, nil
	}
	ms, err := strconv.ParseInt(msStr, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return MsToTime(ms), nil
}

func TimeToMs(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func ParseTimeRFC3339WithTimezone(timeStr string, timezoneStr string) (time.Time, error) {
	if strings.Contains(timeStr, "+") {
		// Replace space with + and remove conflicting Z
		fixed := strings.Replace(timeStr, " ", "+", 1)
		fixed = strings.TrimSuffix(fixed, "Z")
		timeStr = fixed
	}
	parsedTime, err := time.Parse(time.RFC3339, timeStr)
	if err != nil {
		return time.Time{}, err
	}
	location, err := time.LoadLocation(timezoneStr)
	if err != nil {
		return time.Time{}, err
	}
	return parsedTime.In(location), nil
}
