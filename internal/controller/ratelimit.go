package controller

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const rateLimitMaxEntries = 4096

type rateWindow struct {
	count   int
	resetAt time.Time
}

type ipRateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string]rateWindow
	now     func() time.Time
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	return &ipRateLimiter{
		limit:   limit,
		window:  window,
		entries: make(map[string]rateWindow),
		now:     time.Now,
	}
}

func (l *ipRateLimiter) Allow(ip string) bool {
	if ip == "" {
		ip = "unknown"
	}
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.entries == nil {
		l.entries = make(map[string]rateWindow)
	}
	entry, ok := l.entries[ip]
	if !ok || !now.Before(entry.resetAt) {
		if !ok && len(l.entries) >= rateLimitMaxEntries {
			for k, v := range l.entries {
				if !now.Before(v.resetAt) {
					delete(l.entries, k)
				}
			}
			if len(l.entries) >= rateLimitMaxEntries {
				l.entries = make(map[string]rateWindow)
			}
		}
		l.entries[ip] = rateWindow{count: 1, resetAt: now.Add(l.window)}
		return true
	}
	if entry.count >= l.limit {
		return false
	}
	entry.count++
	l.entries[ip] = entry
	return true
}

func (l *ipRateLimiter) Reset() {
	l.mu.Lock()
	l.entries = make(map[string]rateWindow)
	l.mu.Unlock()
}

func (l *ipRateLimiter) Middleware(message string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !l.Allow(c.ClientIP()) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": message})
			return
		}
		c.Next()
	}
}
