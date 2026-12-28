package store

import (
	"context"
	"time"
)

// Device is one that got a client certificate from us.
type Device struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // iphone, android, mac, windows, linux, cli
	Fingerprint string `json:"-"`
	CertID      string `json:"-"`
	CreatedAt   int64  `json:"createdAt"`
	SetUpAt     *int64 `json:"setUpAt"` // when it showed its certificate for the first time
	Seen        string `json:"seen"`
	BlockedAt   *int64 `json:"blockedAt"`
}

const deviceCols = "SELECT id, name, kind, fingerprint, cert_id, created_at, set_up_at, seen, blocked_at FROM devices"

func scanDevice(scan func(...any) error, d *Device) error {
	return scan(&d.ID, &d.Name, &d.Kind, &d.Fingerprint, &d.CertID, &d.CreatedAt, &d.SetUpAt, &d.Seen, &d.BlockedAt)
}

func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	return list(ctx, s.db, scanDevice, deviceCols+" ORDER BY blocked_at IS NOT NULL, created_at DESC, id")
}

func (s *Store) Device(ctx context.Context, id string) (*Device, error) {
	d := &Device{}
	return d, wrap(scanDevice(s.db.QueryRowContext(ctx, deviceCols+" WHERE id = ?", id).Scan, d))
}

func (s *Store) DeviceByPrint(ctx context.Context, print string) (*Device, error) {
	d := &Device{}
	return d, wrap(scanDevice(s.db.QueryRowContext(ctx, deviceCols+" WHERE fingerprint = ?", print).Scan, d))
}

func (s *Store) AddDevice(ctx context.Context, d *Device) error {
	d.ID, d.CreatedAt = NewID(), now()
	_, err := s.db.ExecContext(ctx, "INSERT INTO devices (id, name, kind, fingerprint, cert_id, created_at) VALUES (?, ?, ?, ?, ?, ?)", d.ID, d.Name, d.Kind, d.Fingerprint, d.CertID, d.CreatedAt)
	return wrap(err)
}

// SeeDevice writes down that it was there. Only the first time and once a day something changes.
func (s *Store) SeeDevice(ctx context.Context, d *Device) (first bool, err error) {
	today := time.Now().Format(time.DateOnly)
	if d.SetUpAt != nil && d.Seen == today {
		return false, nil
	}
	return d.SetUpAt == nil, exec(ctx, s.db, "UPDATE devices SET seen = ?, set_up_at = ifnull(set_up_at, ?) WHERE id = ?", today, now(), d.ID)
}

func (s *Store) BlockDevice(ctx context.Context, id string) error {
	return exec(ctx, s.db, "UPDATE devices SET blocked_at = ifnull(blocked_at, ?) WHERE id = ?", now(), id)
}

func (s *Store) DeleteDevice(ctx context.Context, id string) error {
	return exec(ctx, s.db, "DELETE FROM devices WHERE id = ?", id)
}
