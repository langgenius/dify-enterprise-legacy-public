package scheduler

import (
	"fmt"
	"time"
)

const defaultCron = "*/20 * * * * *"

// DurationToCron converts d to a 6-field cron expression (with seconds field).
// Sub-minute durations produce */N * * * * *; minute-aligned produce 0 */N * * * *.
// Returns the 20s default for zero or negative values.
func DurationToCron(d time.Duration) string {
	if d <= 0 {
		return defaultCron
	}
	if d < time.Minute {
		secs := int(d.Seconds())
		if secs < 1 {
			return defaultCron
		}
		return fmt.Sprintf("*/%d * * * * *", secs)
	}
	mins := int(d.Minutes())
	if mins < 1 {
		return defaultCron
	}
	return fmt.Sprintf("0 */%d * * * *", mins)
}
