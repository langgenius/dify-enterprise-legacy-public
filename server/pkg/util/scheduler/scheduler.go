package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	cron "github.com/robfig/cron/v3"
)

type Scheduler struct {
	Name             string
	DifyRedis        *redisutil.DifyRedis
	Logger           *slog.Logger
	isRunning        bool
	ticker           *time.Ticker
	lastUpdate       time.Time
	Schedule         cron.Schedule
	OperationTimeout time.Duration
	Processor        func(ctx context.Context, t time.Time) error

	LockKey string
	mu      sync.Mutex
}

// IsRunning implements Scheduler.
func (o *Scheduler) IsRunning() bool {
	return o.isRunning
}

// Start implements Scheduler.
func (o *Scheduler) Start(ctx context.Context) error {
	o.mu.Lock()
	o.isRunning = true
	o.mu.Unlock()

	if err := o.validateBeforeStart(); err != nil {
		return err
	}

	go o.watch(ctx)
	return nil
}

func (o *Scheduler) validateBeforeStart() error {
	if o.LockKey == "" {
		return fmt.Errorf("lock key is required")
	}
	if o.DifyRedis == nil {
		return fmt.Errorf("redis is required")
	}
	if o.Processor == nil {
		return fmt.Errorf("processor is required")
	}
	return nil
}

func (o *Scheduler) watch(ctx context.Context) {
	o.ResetTimer()
	defer o.ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case t := <-o.ticker.C:
			o.ResetTimer()
			t = t.UTC()

			// Create a distributed lock for this task execution
			lock := o.DifyRedis.NewDistributedLock(o.LockKey, o.OperationTimeout)

			// Try to acquire the lock
			if err := lock.Lock(ctx); err != nil {
				if redisutil.ErrorLockAlreadyExists.Is(err) {
					o.Logger.Info("skipping task - lock already held by another process")
					continue
				}
				o.Logger.Error("failed to acquire Redis lock", "error", err)
				continue
			}

			o.Logger.Info("starting scheduled task", "name", o.Name, "time", t.UTC().String())

			taskCtx, cancel := context.WithTimeout(ctx, o.OperationTimeout)
			go func(t time.Time, taskLock *redisutil.DistributedLock) {
				defer func() {
					if r := recover(); r != nil {
						o.Logger.Error("panic occurred while running scheduled task", "name", o.Name, "panic", r)
					}
				}()

				// Always unlock when done
				defer func() {
					if err := taskLock.Unlock(ctx); err != nil {
						o.Logger.Error("failed to release Redis lock", "error", err)
					}
				}()

				if err := o.Processor(taskCtx, t); err != nil {
					o.Logger.Error("failed to run scheduled task", "name", o.Name, "nextRun", o.Schedule.Next(t).UTC().String(), "error", err)
				} else {
					o.Logger.Info("successfully ran scheduled task", "name", o.Name, "nextRun", o.Schedule.Next(t).UTC().String())
					o.lastUpdate = t
				}
				cancel()
			}(t, lock)
		}
	}
}

func (o *Scheduler) ResetTimer() {
	o.mu.Lock()

	if o.ticker != nil {
		o.ticker.Stop()
	}
	nextCheck := o.Schedule.Next(time.Now().UTC())
	o.ticker = time.NewTicker(time.Until(nextCheck))

	o.mu.Unlock()
}

func ParseCronString(cronString string) (cron.Schedule, error) {
	schedule, err := cron.ParseStandard(cronString)
	if err == nil {
		return schedule, nil
	}
	parser := cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	return parser.Parse(cronString)
}
