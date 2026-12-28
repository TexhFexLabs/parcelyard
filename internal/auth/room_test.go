package auth

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestRoomLetsTheStillestGo(t *testing.T) {
	r := NewRoom(3, 3)
	r.Grace = 0
	ctx := context.Background()
	var guests [3]*Guest
	var ended [3]atomic.Bool
	for i := range guests {
		guests[i] = r.Enter(ctx, "a", "a", func() {
			ended[i].Store(true)
			go func() { time.Sleep(20 * time.Millisecond); guests[i].Leave() }()
		})
		time.Sleep(time.Millisecond)
	}
	if r.Enter(ctx, "a", "a", func() {}) != nil {
		t.Fatal("Vier von derselben Adresse")
	}
	guests[0].Move(func() {}) // now the second one has stood still for the longest time
	start := time.Now()
	fresh := r.Enter(ctx, "b", "b", func() {})
	if fresh == nil || !ended[1].Load() || ended[0].Load() || ended[2].Load() {
		t.Fatal("Der Falsche musste gehen")
	}
	if time.Since(start) < 15*time.Millisecond {
		t.Fatal("Der Platz galt als frei, bevor der andere fertig war")
	}
	if guests[1].Move(func() { t.Error("Wer gehen muss, bekommt noch Zeit") }) {
		t.Fatal("Wer gehen muss, darf weitermachen")
	}
	// Those who only wait for us cannot be sent away.
	for _, g := range []*Guest{guests[0], guests[2], fresh} {
		g.Stay(func() {})
	}
	if r.Enter(ctx, "c", "c", func() {}) != nil {
		t.Fatal("Einlass trotz voller Besetzung")
	}
	fresh.Leave()
	fresh.Leave()
	if r.Enter(ctx, "c", "c", func() {}) == nil {
		t.Fatal("Der Platz wurde nicht frei")
	}
}

func TestRoomKeepsThoseWhoMove(t *testing.T) {
	r := NewRoom(1, 1)
	r.Grace = 50 * time.Millisecond
	first := r.Enter(context.Background(), "a", "a", func() { t.Error("Musste gehen, obwohl er sich gerade bewegt hat") })
	for range 4 {
		time.Sleep(20 * time.Millisecond)
		first.Move(func() {})
		if r.Enter(context.Background(), "b", "b", func() {}) != nil {
			t.Fatal("Einlass trotz voller Besetzung")
		}
	}
}

func TestGeneratedPasswords(t *testing.T) {
	for password, want := range map[string]bool{
		"k7mpx-q2dvf-9hrta": true, "aaaaa-aaaaa-aaaaa": false, "k7mpx-q2dvf": false, "Atlas-Demo-2026": false, "k7mpl-q2dvf-9hrto": false,
	} {
		if LooksGenerated(password) != want {
			t.Errorf("%s: %v", password, !want)
		}
	}
	h := HashGenerated("k7mpx-q2dvf-9hrta")
	if !Generated(h) || !CheckGenerated(h, "k7mpx-q2dvf-9hrta") || CheckGenerated(h, "k7mpx-q2dvf-9hrtb") || CheckGenerated(h, "") || CheckGenerated("$sha256$", "") {
		t.Fatal(h)
	}
}
