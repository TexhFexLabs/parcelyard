package config

import (
	"strings"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/settings"
)

func TestLoad(t *testing.T) {
	env := map[string]string{
		"PARCELYARD_ACCESS_TEAM": "example", "PARCELYARD_ACCESS_AUD": "x",
		"PARCELYARD_R2_BUCKET": "b", "PARCELYARD_R2_ENDPOINT": "https://1.r2.cloudflarestorage.com", "PARCELYARD_R2_KEY_ID": "k", "PARCELYARD_R2_SECRET": "s", "PARCELYARD_R2_MAX_GB": "8.5",
	}
	c, err := load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if c.R2.MaxBytes != 8_500_000_000 || c.AccessTeam != "https://example.cloudflareaccess.com" || c.ChunkSize != 16<<20 || c.Way != settings.Home || c.Name() != "parcelyard" {
		t.Fatalf("%+v", c)
	}
}

func TestLoadNamesEveryMistake(t *testing.T) {
	env := map[string]string{"PARCELYARD_CHUNK_MB": "200", "PARCELYARD_R2_BUCKET": "b", "PARCELYARD_ACCESS_AUD": "x", "PARCELYARD_VOLUMES": "x"}
	_, err := load(func(k string) string { return env[k] })
	for _, want := range []string{"CHUNK_MB", "R2_", "ACCESS_TEAM", "VOLUMES"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s is missing in %v", want, err)
		}
	}
}

func TestSettingsAndEnvironment(t *testing.T) {
	c, err := load(func(k string) string { return map[string]string{"PARCELYARD_RESERVE_GB": "3"}[k] })
	if err != nil {
		t.Fatal(err)
	}
	s := settings.Settings{Way: settings.Proxy, ShareHost: "files.example.org", AdminHost: "files-admin.example.org", Guard: settings.Devices, Sharing: settings.Link,
		ReserveGB: 50, UploadDays: 2, R2: &settings.R2{Bucket: "b", MaxGB: 1}}
	c.Apply(s)
	if c.ReserveBytes != 3e9 || c.UploadTTL != 48*time.Hour || c.R2.Bucket != "b" || c.R2.MaxBytes != 1e9 {
		t.Errorf("%+v", c)
	}
	if c.ShareURL.Host != s.ShareHost || c.AdminURL.Host != s.AdminHost || c.DeviceURL.Host != s.ShareHost {
		t.Errorf("%v %v %v", c.ShareURL, c.AdminURL, c.DeviceURL)
	}
	s.Sharing = settings.Private
	if c.Apply(s); c.ShareURL.Host != s.AdminHost || c.DeviceURL.Host != s.ShareHost {
		t.Errorf("private: %v %v", c.ShareURL, c.DeviceURL)
	}
	s.Sharing, s.Guard = settings.Link, settings.Inside
	if c.Apply(s); c.AdminURL != nil {
		t.Errorf("inside: %v", c.AdminURL)
	}
	s.Guard, s.AdminHost = settings.Nothing, ""
	if c.Apply(s); c.AdminURL.Host != s.ShareHost {
		t.Errorf("nothing: %v", c.AdminURL)
	}
	s.Way = settings.Home
	if c.Apply(s); c.AdminURL != nil || c.ShareURL != nil || c.DeviceURL != nil {
		t.Errorf("home: %v", c.ShareURL)
	}
}
