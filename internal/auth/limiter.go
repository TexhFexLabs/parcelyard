package auth

import (
	"math"
	"sync"
	"time"
)

// Limiter slows down guessing. After a few free tries every further failure doubles the wait. Failures fade slowly,
// one per Fade, so pausing does not give an attacker a fresh start.
// It lives in memory only, so visitor addresses are never written anywhere.
type Limiter struct {
	Free int           // tries without a wait
	Max  time.Duration // longest wait
	Fade time.Duration // time after which one failure is forgotten

	mu    sync.Mutex
	seen  map[string]*attempts
	swept time.Time
	now   func() time.Time
}

type attempts struct {
	failed float64
	until  time.Time
	last   time.Time
}

const maxSeen = 20_000 // about 3 MB

func NewLimiter(free int, max, fade time.Duration) *Limiter {
	return &Limiter{Free: free, Max: max, Fade: fade, seen: map[string]*attempts{}, now: time.Now}
}

func (l *Limiter) fade(a *attempts, now time.Time) {
	a.failed = math.Max(0, a.failed-float64(now.Sub(a.last))/float64(l.Fade))
	a.last = now
}

func (l *Limiter) sweep(now time.Time) {
	if len(l.seen) < maxSeen && now.Sub(l.swept) < time.Minute {
		return
	}
	l.swept = now
	for k, a := range l.seen {
		if l.fade(a, now); a.failed == 0 {
			delete(l.seen, k)
		}
	}
	if len(l.seen) < maxSeen {
		return
	}
	for k := range l.seen { // someone uses very many addresses: the shared limit still holds
		if len(l.seen) < maxSeen*9/10 {
			break
		}
		delete(l.seen, k)
	}
}

// Take reserves one try and returns how long to wait instead if it is too early. The try counts as failed
// until Forgive or Undo is called, so parallel guesses cannot slip through.
func (l *Limiter) Take(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	a := l.seen[key]
	if a == nil {
		a = &attempts{last: now}
		l.seen[key] = a
	}
	if wait := a.until.Sub(now); wait > 0 {
		return wait
	}
	l.fade(a, now)
	a.failed++
	if over := int(math.Ceil(a.failed)) - l.Free; over >= 0 {
		a.until = now.Add(min(l.Max, time.Second<<min(over, 20)))
	}
	return 0
}

// Undo takes back one try that did not turn out to be a wrong guess.
func (l *Limiter) Undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.seen[key]; a != nil {
		a.failed = math.Max(0, a.failed-1)
		a.until = time.Time{}
	}
}

// Forgive forgets everything about the key.
func (l *Limiter) Forgive(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.seen, key)
}
