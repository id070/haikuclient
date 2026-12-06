package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/id070/haikuclient/internal/autoconfig"
)

type Account struct {
	ID             int64
	Email          string
	Server         autoconfig.Server
	ProviderID     string
	PasswordSealed []byte
	ColorIndex     int
	AuthFailures   int
	LastErrorShort string
	LastErrorFull  string
	CreatedAt      time.Time
}

const accountCols = `id, email, host, port, security, username, provider_id, password_sealed,
	color_index, auth_failures, last_error_short, last_error_full, created_at`

type scanner interface{ Scan(dest ...any) error }

func scanAccount(r scanner) (Account, error) {
	var a Account
	var sec string
	var created int64
	err := r.Scan(&a.ID, &a.Email, &a.Server.Host, &a.Server.Port, &sec, &a.Server.Username,
		&a.ProviderID, &a.PasswordSealed, &a.ColorIndex, &a.AuthFailures,
		&a.LastErrorShort, &a.LastErrorFull, &created)
	a.Server.Security = autoconfig.Security(sec)
	a.CreatedAt = time.Unix(created, 0).UTC()
	return a, err
}

// AddAccount inserts a and returns its id. ColorIndex is the first unused 0..7,
// else id%8. A duplicate email yields ErrDuplicate.
func (s *Store) AddAccount(a Account) (int64, error) {
	a.Email = strings.ToLower(strings.TrimSpace(a.Email))
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("store: AddAccount: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT color_index FROM accounts`)
	if err != nil {
		return 0, fmt.Errorf("store: AddAccount: %w", err)
	}
	var used [8]bool
	for rows.Next() {
		var c int
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return 0, fmt.Errorf("store: AddAccount: %w", err)
		}
		if c >= 0 && c < 8 {
			used[c] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("store: AddAccount: %w", err)
	}
	color := -1
	for i, u := range used {
		if !u {
			color = i
			break
		}
	}

	created := a.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	res, err := tx.Exec(`INSERT INTO accounts (email, host, port, security, username, provider_id,
		password_sealed, color_index, created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		a.Email, a.Server.Host, a.Server.Port, string(a.Server.Security), a.Server.Username,
		a.ProviderID, a.PasswordSealed, maxInt(color, 0), created.Unix())
	if err != nil {
		if isUnique(err) {
			return 0, ErrDuplicate
		}
		return 0, fmt.Errorf("store: AddAccount: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: AddAccount: %w", err)
	}
	if color < 0 {
		if _, err := tx.Exec(`UPDATE accounts SET color_index=? WHERE id=?`, int(id%8), id); err != nil {
			return 0, fmt.Errorf("store: AddAccount: %w", err)
		}
	}
	return id, tx.Commit()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (s *Store) ListAccounts() ([]Account, error) {
	rows, err := s.db.Query(`SELECT ` + accountCols + ` FROM accounts ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: ListAccounts: %w", err)
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("store: ListAccounts: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetAccount(id int64) (Account, error) {
	a, err := scanAccount(s.db.QueryRow(`SELECT `+accountCols+` FROM accounts WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("store: GetAccount: %w", err)
	}
	return a, nil
}

func (s *Store) DeleteAccount(id int64) error {
	return affected(s.db.Exec(`DELETE FROM accounts WHERE id=?`, id))
}

// UpdatePassword replaces the sealed password and clears failure state.
func (s *Store) UpdatePassword(id int64, sealed []byte) error {
	return affected(s.db.Exec(`UPDATE accounts SET password_sealed=?, auth_failures=0,
		last_error_short='', last_error_full='' WHERE id=?`, sealed, id))
}

func (s *Store) SetAccountError(id int64, authFailures int, short, full string) error {
	return affected(s.db.Exec(`UPDATE accounts SET auth_failures=?, last_error_short=?,
		last_error_full=? WHERE id=?`, authFailures, short, full, id))
}
