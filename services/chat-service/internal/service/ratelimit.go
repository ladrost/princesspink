// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"slices"
	"sync"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

const sweepThreshold = 1024

// SlidingWindowRateLimiter enforces a thread-safe per-user sliding window
// message cap while pruning idle user buckets to keep memory bounded.
type SlidingWindowRateLimiter struct {
	buckets map[uuid.UserID][]time.Time
	window  time.Duration
	limit   int
	mu      sync.Mutex
}

// NewSlidingWindowRateLimiter constructs a [SlidingWindowRateLimiter] allowing
// at most limit requests per user inside any sliding window duration.
func NewSlidingWindowRateLimiter(limit int, window time.Duration) *SlidingWindowRateLimiter {
	if limit < 1 {
		limit = 1
	}
	if window <= 0 {
		window = time.Second
	}
	return &SlidingWindowRateLimiter{
		buckets: make(map[uuid.UserID][]time.Time),
		limit:   limit,
		window:  window,
	}
}

// Allow reports whether userID may send another message at timestamp now.
func (l *SlidingWindowRateLimiter) Allow(userID uuid.UserID, now time.Time) bool {
	if l == nil || userID.IsNil() {
		return false
	}
	ts := now.UTC()
	cutoff := ts.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) >= sweepThreshold {
		l.pruneExpiredLocked(cutoff)
	}

	entries := pruneWindowEntries(l.buckets[userID], cutoff)
	if len(entries) >= l.limit {
		l.buckets[userID] = entries
		return false
	}
	entries = append(entries, ts)
	l.buckets[userID] = entries
	return true
}

func (l *SlidingWindowRateLimiter) pruneExpiredLocked(cutoff time.Time) {
	for uid, entries := range l.buckets {
		remaining := pruneWindowEntries(entries, cutoff)
		if len(remaining) == 0 {
			delete(l.buckets, uid)
		} else {
			l.buckets[uid] = remaining
		}
	}
}

func pruneWindowEntries(entries []time.Time, cutoff time.Time) []time.Time {
	idx := 0
	for idx < len(entries) && !entries[idx].After(cutoff) {
		idx++
	}
	if idx == 0 {
		return entries
	}
	if idx >= len(entries) {
		return nil
	}
	return slices.Clone(entries[idx:])
}
