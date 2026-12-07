package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/id070/haikuclient/internal/autoconfig"
)

// GetBody returns the cached raw message; ok is false if none is stored.
func (s *Store) GetBody(messageID int64) ([]byte, bool, error) {
	var raw []byte
	err := s.db.QueryRow(`SELECT raw FROM bodies WHERE message_id=?`, messageID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: GetBody: %w", err)
	}
	return raw, true, nil
}

func (s *Store) PutBody(messageID int64, raw []byte) error {
	if raw == nil {
		raw = []byte{}
	}
	_, err := s.db.Exec(`INSERT INTO bodies (message_id, raw) VALUES (?,?)
		ON CONFLICT(message_id) DO UPDATE SET raw=excluded.raw`, messageID, raw)
	if err != nil {
		return fmt.Errorf("store: PutBody: %w", err)
	}
	return nil
}

func (s *Store) GetAutoconfig(domain string) (autoconfig.Result, bool, error) {
	var r autoconfig.Result
	var sec string
	err := s.db.QueryRow(`SELECT host, port, security, username, source, provider_id
		FROM autoconfig_cache WHERE domain=?`, domain).
		Scan(&r.Server.Host, &r.Server.Port, &sec, &r.Server.Username, &r.Source, &r.ProviderID)
	if errors.Is(err, sql.ErrNoRows) {
		return autoconfig.Result{}, false, nil
	}
	if err != nil {
		return autoconfig.Result{}, false, fmt.Errorf("store: GetAutoconfig: %w", err)
	}
	r.Server.Security = autoconfig.Security(sec)
	return r, true, nil
}

func (s *Store) PutAutoconfig(domain string, r autoconfig.Result) error {
	_, err := s.db.Exec(`INSERT INTO autoconfig_cache (domain, host, port, security, username, source, provider_id)
		VALUES (?,?,?,?,?,?,?) ON CONFLICT(domain) DO UPDATE SET host=excluded.host, port=excluded.port,
		security=excluded.security, username=excluded.username, source=excluded.source,
		provider_id=excluded.provider_id`,
		domain, r.Server.Host, r.Server.Port, string(r.Server.Security), r.Server.Username, r.Source, r.ProviderID)
	if err != nil {
		return fmt.Errorf("store: PutAutoconfig: %w", err)
	}
	return nil
}

// AllowImages remembers that remote images are allowed for sender.
func (s *Store) AllowImages(sender string) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO allowed_images (sender) VALUES (?)`, strings.ToLower(sender))
	if err != nil {
		return fmt.Errorf("store: AllowImages: %w", err)
	}
	return nil
}

func (s *Store) ImagesAllowed(sender string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM allowed_images WHERE sender=?`, strings.ToLower(sender)).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("store: ImagesAllowed: %w", err)
	}
	return n > 0, nil
}

// GetSetting returns a stored setting; ok is false if it is not set.
func (s *Store) GetSetting(key string) ([]byte, bool, error) {
	var v []byte
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: GetSetting: %w", err)
	}
	return v, true, nil
}

// PutSetting stores value under key; a nil value deletes the setting.
func (s *Store) PutSetting(key string, value []byte) error {
	var err error
	if value == nil {
		_, err = s.db.Exec(`DELETE FROM settings WHERE key=?`, key)
	} else {
		_, err = s.db.Exec(`INSERT INTO settings (key, value) VALUES (?,?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	}
	if err != nil {
		return fmt.Errorf("store: PutSetting: %w", err)
	}
	return nil
}
