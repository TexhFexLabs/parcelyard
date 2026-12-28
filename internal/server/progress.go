package server

import (
	"net/http"
	"regexp"
	"time"
)

// A page cannot see how far a download of the browser is, but we can. So it adds a random number to the address of the
// download and asks for that number afterwards. Only who made it up knows it. All of it is in memory, and gone a minute
// after the download. It tells how much was sent, nothing about the file or the visitor.

const (
	watchedLife = time.Minute
	watchedMost = 2000
)

var watchNumber = regexp.MustCompile(`^[a-z0-9]{20,40}$`)

// watch is called with the lock held. A browser that resumes uses the same address again, the newer answer counts then.
func (b *liveBook) watch(number string, x *sending) {
	if !watchNumber.MatchString(number) {
		return
	}
	if len(b.watched) >= watchedMost {
		b.forget()
		if len(b.watched) >= watchedMost {
			return // the download works without
		}
	}
	if b.watched == nil {
		b.watched = map[string]*sending{}
	}
	b.watched[number] = x
}

func (b *liveBook) forget() {
	for number, x := range b.watched {
		if !x.ended.IsZero() && time.Since(x.ended) > watchedLife {
			delete(b.watched, number)
		}
	}
}

func (s *Server) getProgress(w http.ResponseWriter, r *http.Request) error {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	s.live.forget()
	x := s.live.watched[r.PathValue("number")]
	if x == nil {
		return errNotFound
	}
	return ok(w, map[string]any{"done": x.from + x.sent.Load(), "total": x.from + x.length, "ended": !x.ended.IsZero()})
}
