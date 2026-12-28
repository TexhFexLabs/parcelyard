package auth

import (
	"testing"
	"time"
)

// TestPausesDoNotResetTheLimit guesses for six hours, always with the pause that suits the attacker best.
func TestPausesDoNotResetTheLimit(t *testing.T) {
	for _, pause := range []time.Duration{10100 * time.Millisecond, 61 * time.Second, 5 * time.Minute} {
		l := NewLimiter(50, 30*time.Second, time.Minute)
		now := time.Unix(0, 0)
		l.now = func() time.Time { return now }
		guesses := 0
		for now.Before(time.Unix(0, 0).Add(6 * time.Hour)) {
			for l.Take("share") == 0 {
				guesses++
			}
			now = now.Add(pause)
		}
		if guesses > 900 { // the free tries, one per minute that fades, and what the longest wait lets through
			t.Errorf("%d Versuche in sechs Stunden mit Pausen von %v", guesses, pause)
		}
	}
}
