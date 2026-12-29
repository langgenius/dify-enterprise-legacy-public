package server

import (
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	"golang.org/x/time/rate"
)

const (
	launchRateLimitPerMinute = 10
	launchRateLimitBurst     = 3
	launchRateLimitTTL       = 10 * time.Minute
)

type launchRateLimiter struct {
	mu        sync.Mutex
	limit     rate.Limit
	burst     int
	clients   map[string]*launchClientLimiter
	lastSweep time.Time
}

type launchClientLimiter struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

func newLaunchRateLimiter(limit rate.Limit, burst int) *launchRateLimiter {
	return &launchRateLimiter{
		limit:   limit,
		burst:   burst,
		clients: make(map[string]*launchClientLimiter),
	}
}

func (l *launchRateLimiter) allow(clientIP string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastSweep) > launchRateLimitTTL {
		for key, client := range l.clients {
			if now.Sub(client.lastSeen) > launchRateLimitTTL {
				delete(l.clients, key)
			}
		}
		l.lastSweep = now
	}

	client := l.clients[clientIP]
	if client == nil {
		client = &launchClientLimiter{
			limiter: rate.NewLimiter(l.limit, l.burst),
		}
		l.clients[clientIP] = client
	}
	client.lastSeen = now
	return client.limiter.Allow()
}

func launchRateLimitMiddleware(limiter *launchRateLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil {
			c.Next()
			return
		}
		clientIP := c.ClientIP()
		if !limiter.allow(clientIP, time.Now()) {
			slog.Warn(
				"plugin launch rate limit exceeded",
				"client_ip", clientIP,
				"path", c.Request.URL.Path,
				"limit_per_minute", float64(limiter.limit)*float64(time.Minute/time.Second),
				"burst", limiter.burst,
			)
			c.AbortWithStatus(http.StatusTooManyRequests)
			return
		}
		c.Next()
	}
}

func newConfiguredLaunchRateLimiter(conf *config.Server) *launchRateLimiter {
	perMinute := int32(launchRateLimitPerMinute)
	if conf != nil && conf.LaunchRateLimitPerMinute != nil {
		perMinute = conf.GetLaunchRateLimitPerMinute()
	}
	if perMinute <= 0 {
		return nil
	}

	burst := int32(launchRateLimitBurst)
	if conf != nil && conf.LaunchRateLimitBurst != nil {
		burst = conf.GetLaunchRateLimitBurst()
	}
	if burst <= 0 {
		burst = launchRateLimitBurst
	}

	return newLaunchRateLimiter(rate.Every(time.Minute/time.Duration(perMinute)), int(burst))
}
