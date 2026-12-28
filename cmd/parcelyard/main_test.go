package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/server"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// TestStopsInTime fills the server with downloads nobody reads and asks it to stop. Docker waits 30 seconds.
func TestStopsInTime(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	probe.Close()
	dir := t.TempDir()
	for k, v := range map[string]string{"PARCELYARD_ADDR": addr, "PARCELYARD_DATA": dir, "PARCELYARD_RESERVE_GB": "0"} {
		t.Setenv(k, v)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx) }()
	for health(context.Background()) != nil {
		select {
		case err := <-done:
			t.Fatalf("Start: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	st, err := store.Open(filepath.Join(dir, "parcelyard.db"))
	if err != nil {
		t.Fatal(err)
	}
	code, err := server.NewSetupCode(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	call := func(method, path string, body []byte, in, out any) {
		t.Helper()
		if in != nil {
			body, _ = json.Marshal(in)
		}
		req, _ := http.NewRequest(method, "http://"+addr+"/api/admin"+path, bytes.NewReader(body))
		req.Header.Set("X-Parcelyard", "1")
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode >= 300 {
			t.Fatalf("%s: %d %s", path, res.StatusCode, raw)
		}
		if out != nil {
			json.Unmarshal(raw, out)
		}
	}
	call("POST", "/setup", nil, map[string]string{"code": code, "password": "ein langes Testpasswort"}, nil)
	data := make([]byte, 8<<20)
	var u struct{ ID, State string }
	call("POST", "/uploads", nil, map[string]any{"name": "a.bin", "size": len(data)}, &u)
	call("PUT", "/uploads/"+u.ID+"/parts/0", data, nil, nil)
	call("POST", "/uploads/"+u.ID+"/complete", nil, map[string]any{}, nil)
	for u.State != "done" {
		time.Sleep(20 * time.Millisecond)
		call("GET", "/uploads/"+u.ID, nil, nil, &u)
	}
	var sh struct {
		Slug     string
		Versions []struct{ Items []struct{ ID string } }
	}
	call("POST", "/shares", nil, map[string]any{"name": "s", "maxDownloads": 1000, "version": map[string]any{"files": []any{map[string]any{"fileId": u.ID}}}}, &sh)
	for range 280 {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fmt.Fprintf(c, "GET /d/%s/%s/a.bin HTTP/1.1\r\nHost: x\r\n\r\n", sh.Slug, sh.Versions[0].Items[0].ID)
	}
	time.Sleep(500 * time.Millisecond)
	start := time.Now()
	stop()
	select {
	case err := <-done:
		if took := time.Since(start); err != nil || took > 13*time.Second {
			t.Fatalf("Beendet nach %v: %v", took, err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Läuft nach 15 Sekunden noch")
	}
}
