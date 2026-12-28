package cli

import (
	"context"
	"sync"
	"time"
)

const (
	lanesFirst = 3
	lanesMin   = 2
	lanesMax   = 8
)

// pace looks for the number of parts at once that brings the most, like the class Pace of the web interface: one more
// as long as that makes a clear difference, one less when it does not, and from few again after trouble. All files of
// one command share it.
type pace struct {
	mu          sync.Mutex
	lanes, busy int
	free        chan struct{} // closed when there may be room
	best        float64
	up          int
	moved       int64
	since       time.Time
}

func newPace() *pace {
	return &pace{lanes: lanesFirst, up: 1, free: make(chan struct{}), since: time.Now()}
}

func (p *pace) enter(ctx context.Context) error {
	for {
		p.mu.Lock()
		if ctx.Err() == nil && p.busy < p.lanes {
			p.busy++
			p.mu.Unlock()
			return nil
		}
		free := p.free
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-free:
		}
	}
}

func (p *pace) leave() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.busy--
	close(p.free)
	p.free = make(chan struct{})
}

// arrived counts a confirmed part. One look after as many parts as are on their way, so every lane has had its turn.
func (p *pace) arrived(n, chunk int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.moved += n
	if took := time.Since(p.since); p.moved >= int64(p.lanes)*chunk && took > time.Second {
		p.report(float64(p.moved) / took.Seconds())
		p.moved, p.since = 0, time.Now()
	}
}

func (p *pace) report(speed float64) {
	switch {
	case speed > p.best*1.08:
		p.up = 1
	case speed < p.best*0.85:
		p.up = -1
	default:
		p.up = 0
	}
	if p.up != 0 {
		p.best = speed
	} else {
		p.best = max(p.best*0.97, speed)
	}
	p.lanes = min(lanesMax, max(lanesMin, p.lanes+p.up))
}

func (p *pace) stumble() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lanes, p.best = max(lanesMin, p.lanes/2), 0
}
