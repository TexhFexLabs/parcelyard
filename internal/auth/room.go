package auth

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Room holds the requests of one kind that are being answered at the same moment. One rule for every kind: whoever is
// new gets in, and if the room is full, the one that has not moved for the longest time has to leave. So people who
// only stand around cannot keep others out, however many they are. Who moved just now never has to leave: in a flood
// that is faster than that, new ones are turned away, and those who are being served stay.
//
// If nobody stands still, the network with the most places gives one to a network that has fewer. So a few networks can
// fill a room, but not keep it.
type Room struct {
	PerKey, Total int
	Grace         time.Duration // who moved within this time stays

	mu    sync.Mutex
	in    []*Guest
	live  int            // without those who were told to leave
	byKey map[string]int // places per address
	byNet map[string]int // and per wider network
}

const (
	idleOwn = 30 * time.Second // from then on a visitor makes way for another request of the same address
	leaving = 5 * time.Second  // so long we wait for someone to be out of the door
)

// Guest is one request in a room. A nil Guest is fine, it stands for the owner, who needs no room.
type Guest struct {
	room  *Room
	key   string
	net   string
	end   func()
	moved time.Time
	stays bool
	gone  bool
	out   chan struct{}
}

func NewRoom(perKey, total int) *Room {
	return &Room{PerKey: perKey, Total: total, Grace: time.Second, byKey: map[string]int{}, byNet: map[string]int{}}
}

// Enter returns nil if the address already has as many requests in the room as it may. end has to make the request
// stop at once; it is called when the guest must leave.
func (r *Room) Enter(ctx context.Context, key, network string, end func()) *Guest {
	g := &Guest{room: r, key: key, net: network, end: end, moved: time.Now(), out: make(chan struct{})}
	r.mu.Lock()
	var old *Guest
	switch {
	case r.byKey[key] >= r.PerKey:
		old = r.stillest(func(x *Guest) bool { return x.key == key && time.Since(x.moved) > idleOwn })
	case r.live >= r.Total:
		if old = r.stillest(func(x *Guest) bool { return time.Since(x.moved) > r.Grace }); old == nil {
			most := 0
			for _, n := range r.byNet {
				most = max(most, n)
			}
			if most > r.byNet[network]+1 {
				old = r.stillest(func(x *Guest) bool { return r.byNet[x.net] == most })
			}
		}
	default:
		r.add(g)
		r.mu.Unlock()
		return g
	}
	if old == nil {
		r.mu.Unlock()
		return nil
	}
	r.dismiss(old)
	r.add(g)
	r.mu.Unlock()
	// The place is only free when the other one has really stopped.
	select {
	case <-old.out:
	case <-ctx.Done():
	case <-time.After(leaving):
	}
	select {
	case <-old.out:
		return g
	default:
		g.Leave()
		return nil
	}
}

func (r *Room) add(g *Guest) {
	r.in = append(r.in, g)
	r.live++
	r.byKey[g.key]++
	r.byNet[g.net]++
}

func (r *Room) stillest(may func(*Guest) bool) (found *Guest) {
	for _, g := range r.in {
		if !g.gone && !g.stays && (found == nil || g.moved.Before(found.moved)) && may(g) {
			found = g
		}
	}
	return
}

func (r *Room) dismiss(g *Guest) {
	if g.gone {
		return
	}
	g.gone = true
	r.live--
	if r.byKey[g.key]--; r.byKey[g.key] == 0 {
		delete(r.byKey, g.key)
	}
	if r.byNet[g.net]--; r.byNet[g.net] == 0 {
		delete(r.byNet, g.net)
	}
	g.end()
}

// Move notes that the request got on and lets more pass, for example a later deadline. It returns false if the guest
// has to leave; then nothing is let through any more.
func (g *Guest) Move(more func()) bool {
	if g == nil {
		more()
		return true
	}
	g.room.mu.Lock()
	defer g.room.mu.Unlock()
	if g.gone {
		return false
	}
	g.moved = time.Now()
	more()
	return true
}

// Stay is Move for a request that no longer waits for its visitor. Nobody can take its place now.
func (g *Guest) Stay(more func()) bool {
	return g.Move(func() {
		if g != nil {
			g.stays = true
		}
		more()
	})
}

// End makes the request stop.
func (g *Guest) End() {
	g.room.mu.Lock()
	defer g.room.mu.Unlock()
	g.room.dismiss(g)
}

// Leave frees the place. It may be called twice.
func (g *Guest) Leave() {
	if g == nil {
		return
	}
	g.room.mu.Lock()
	defer g.room.mu.Unlock()
	at := slices.Index(g.room.in, g)
	if at < 0 {
		return
	}
	g.room.in = slices.Delete(g.room.in, at, at+1)
	if !g.gone {
		g.end = func() {}
		g.room.dismiss(g)
	}
	close(g.out)
}
