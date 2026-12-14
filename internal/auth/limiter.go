package auth

import "time"

const (
	maxFailures = 5
	lockout     = 5 * time.Minute
	failureSpan = 15 * time.Minute
)

type failureEntry struct {
	count int
	since time.Time
	until time.Time
}

// retryAfter reports how long the address must wait, or 0 when it may try.
func (a *Auth) retryAfter(ip string) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry := a.failures[ip]
	if entry == nil {
		return 0
	}
	if entry.until.IsZero() {
		return 0
	}
	if wait := entry.until.Sub(a.now()); wait > 0 {
		return wait
	}
	delete(a.failures, ip)
	return 0
}

func (a *Auth) fail(ip string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if len(a.failures) > 1000 {
		for key, entry := range a.failures {
			expired := !entry.until.IsZero() && now.After(entry.until)
			if now.Sub(entry.since) > failureSpan && (entry.until.IsZero() || expired) {
				delete(a.failures, key)
			}
		}
	}
	entry := a.failures[ip]
	if entry == nil || now.Sub(entry.since) > failureSpan {
		entry = &failureEntry{since: now}
		a.failures[ip] = entry
	}
	entry.count++
	if entry.count >= maxFailures {
		entry.until = now.Add(lockout)
		entry.count = 0
		entry.since = now
	}
}

func (a *Auth) succeed(ip string) {
	a.mu.Lock()
	delete(a.failures, ip)
	a.mu.Unlock()
}
