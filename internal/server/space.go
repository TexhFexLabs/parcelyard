package server

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// The page about storage: what lies where, how it grew, how fast it is and how the disks are doing.

type diskView struct {
	Name    string           `json:"name"`
	Default bool             `json:"default"`
	Error   bool             `json:"error"`
	Total   int64            `json:"total"`
	Free    int64            `json:"free"` // what the system reports
	Room    int64            `json:"room"` // of it for new files, without the reserve
	Other   int64            `json:"other"`
	Used    store.Space      `json:"used"`
	Largest []store.Large    `json:"largest"`
	Days    []store.SpaceDay `json:"days"`
	Health  *diskHealth      `json:"health"`
}

func (s *Server) viewDisks(ctx context.Context) ([]diskView, error) {
	use, err := s.store.SpaceUse(ctx)
	if err != nil {
		return nil, err
	}
	basic, err := s.viewVolumes(ctx)
	if err != nil {
		return nil, err
	}
	out := []diskView{}
	for i, v := range s.volumes() {
		d := diskView{Name: v.Name, Default: basic[i].Default, Error: basic[i].Error, Total: basic[i].Total, Room: basic[i].Free, Used: use[v.Name], Largest: []store.Large{}, Days: []store.SpaceDay{}}
		if v.Name == s.cfg.MainName {
			main := use[""]
			d.Used.Files += main.Files
			d.Used.Trash += main.Trash
			d.Used.Earlier += main.Earlier
			d.Used.Uploads += main.Uploads
		}
		if free, _, err := freeOn(v.Dir); err == nil {
			d.Free = free
			d.Other = max(0, d.Total-free-d.Used.Sum())
		}
		out = append(out, d)
	}
	return out, nil
}

const (
	largestShown = 8
	lineDays     = 30 // so far back a real download counts for the suggestion
)

func (s *Server) getSpace(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	disks, err := s.viewDisks(ctx)
	if err != nil {
		return err
	}
	large, err := s.store.Largest(ctx, largestShown)
	if err != nil {
		return err
	}
	days, err := s.store.SpaceDays(ctx, 366)
	if err != nil {
		return err
	}
	health := s.readHealth()
	for i := range disks {
		d := &disks[i]
		for _, l := range large {
			if l.Place == d.Name || l.Place == "" && d.Name == s.cfg.MainName {
				d.Largest = append(d.Largest, l)
			}
		}
		for _, p := range days {
			if p.Place == d.Name {
				d.Days = append(d.Days, p)
			}
		}
		if h, found := health.disks[d.Name]; found {
			d.Health = &h
		}
	}
	status, err := s.mirror.Status(ctx)
	if err != nil {
		return err
	}
	cloud := struct {
		r2.Status
		Largest []store.Large    `json:"largest"`
		Days    []store.SpaceDay `json:"days"`
	}{status, []store.Large{}, []store.SpaceDay{}}
	if status.Enabled {
		if cloud.Largest, err = s.store.LargestInR2(ctx, largestShown); err != nil {
			return err
		}
		for _, p := range days {
			if p.Place == "r2" {
				cloud.Days = append(cloud.Days, p)
			}
		}
	}
	speeds, err := s.store.Speeds(ctx)
	if err != nil {
		return err
	}
	line, err := s.store.Setting(ctx, "home_upload")
	if err != nil {
		return err
	}
	mbit, _ := strconv.ParseFloat(line, 64)
	best, err := s.store.BestLine(ctx, lineDays)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{
		"disks": disks, "r2": cloud, "reserve": s.cfg.ReserveBytes, "speeds": speeds, "health": health,
		// Megabits per second, as the providers write it. 0: not known.
		"homeUpload": mbit, "homeSeen": math.Round(float64(max(best, s.live.best.Load()))*8/1e5) / 10,
		"trashDays": int(trashLife.Hours() / 24), "keptVersions": store.KeptVersions,
	})
}

func (s *Server) putHomeLine(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Upload float64 }](w, r, smallBody)
	if err != nil {
		return err
	}
	if !(in.Upload >= 0 && in.Upload <= 100_000) {
		return bad("A number in Mbit/s is expected.")
	}
	value := ""
	if in.Upload > 0 {
		value = strconv.FormatFloat(in.Upload, 'f', -1, 64)
	}
	if err := s.store.SetSetting(r.Context(), "home_upload", value); err != nil {
		return err
	}
	return done(w)
}

// watchSpace writes down one point per day for every place, and the fastest download.
func (s *Server) watchSpace(ctx context.Context) {
	for {
		if err := s.noteSpace(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("keeping the usage", "error", err)
		}
		select {
		case <-ctx.Done():
			if err := s.noteLine(context.WithoutCancel(ctx)); err != nil {
				s.log.Error("keeping the usage", "error", err)
			}
			return
		case <-time.After(time.Hour):
		}
	}
}

func (s *Server) noteLine(ctx context.Context) error {
	if best := s.live.best.Swap(0); best > 0 {
		return s.store.NoteLine(ctx, best)
	}
	return nil
}

func (s *Server) noteSpace(ctx context.Context) error {
	if err := s.noteLine(ctx); err != nil {
		return err
	}
	disks, err := s.viewDisks(ctx)
	if err != nil {
		return err
	}
	today := time.Now().Format(time.DateOnly)
	for _, d := range disks {
		if d.Error {
			continue
		}
		if err := s.store.NoteSpace(ctx, store.SpaceDay{Place: d.Name, Day: today, Used: d.Used.Sum(), Other: d.Other, Free: d.Free}); err != nil {
			return err
		}
	}
	if st, err := s.mirror.Status(ctx); err != nil {
		return err
	} else if st.Enabled {
		if err := s.store.NoteSpace(ctx, store.SpaceDay{Place: "r2", Day: today, Used: st.Bytes, Free: max(0, st.MaxBytes-st.Bytes)}); err != nil {
			return err
		}
	}
	return s.store.TidySpace(ctx)
}
