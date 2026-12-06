package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type Folder struct {
	ID, AccountID int64
	Kind          string // "inbox" | "junk"
	Name          string
	UIDValidity   uint32
	Bootstrapped  bool
}

// EnsureFolder returns the folder of the given kind, creating it if absent.
// If it exists under a different name it is a different mailbox: the name is
// updated and the folder is reset (messages deleted, uid_validity 0,
// bootstrapped false) in one transaction.
func (s *Store) EnsureFolder(accountID int64, kind, name string) (Folder, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Folder{}, fmt.Errorf("store: EnsureFolder: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT OR IGNORE INTO folders (account_id, kind, name) VALUES (?,?,?)`,
		accountID, kind, name); err != nil {
		return Folder{}, fmt.Errorf("store: EnsureFolder: %w", err)
	}
	var f Folder
	var v int64
	err = tx.QueryRow(`SELECT id, account_id, kind, name, uid_validity, bootstrapped
		FROM folders WHERE account_id=? AND kind=?`, accountID, kind).
		Scan(&f.ID, &f.AccountID, &f.Kind, &f.Name, &v, &f.Bootstrapped)
	if err != nil {
		return Folder{}, fmt.Errorf("store: EnsureFolder: %w", err)
	}
	f.UIDValidity = uint32(v)
	if f.Name != name {
		if _, err := tx.Exec(`DELETE FROM messages WHERE folder_id=?`, f.ID); err != nil {
			return Folder{}, fmt.Errorf("store: EnsureFolder: %w", err)
		}
		if _, err := tx.Exec(`UPDATE folders SET name=?, uid_validity=0, bootstrapped=0 WHERE id=?`, name, f.ID); err != nil {
			return Folder{}, fmt.Errorf("store: EnsureFolder: %w", err)
		}
		f.Name, f.UIDValidity, f.Bootstrapped = name, 0, false
	}
	if err := tx.Commit(); err != nil {
		return Folder{}, fmt.Errorf("store: EnsureFolder: %w", err)
	}
	return f, nil
}

// GetFolder returns the folder row by id, or ErrNotFound.
func (s *Store) GetFolder(id int64) (Folder, error) {
	var f Folder
	var v int64
	err := s.db.QueryRow(`SELECT id, account_id, kind, name, uid_validity, bootstrapped
		FROM folders WHERE id=?`, id).
		Scan(&f.ID, &f.AccountID, &f.Kind, &f.Name, &v, &f.Bootstrapped)
	if errors.Is(err, sql.ErrNoRows) {
		return Folder{}, ErrNotFound
	}
	if err != nil {
		return Folder{}, fmt.Errorf("store: GetFolder: %w", err)
	}
	f.UIDValidity = uint32(v)
	return f, nil
}

// ResetFolder deletes the folder's messages and records a new UIDVALIDITY.
func (s *Store) ResetFolder(folderID int64, uidValidity uint32) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: ResetFolder: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM messages WHERE folder_id=?`, folderID); err != nil {
		return fmt.Errorf("store: ResetFolder: %w", err)
	}
	if err := affected(tx.Exec(`UPDATE folders SET uid_validity=?, bootstrapped=0 WHERE id=?`,
		int64(uidValidity), folderID)); err != nil {
		return fmt.Errorf("store: ResetFolder: %w", err)
	}
	return tx.Commit()
}

func (s *Store) SetBootstrapped(folderID int64) error {
	return affected(s.db.Exec(`UPDATE folders SET bootstrapped=1 WHERE id=?`, folderID))
}

type Message struct {
	ID, AccountID, FolderID int64
	UID                     uint32
	FromName, FromAddr      string
	Subject                 string
	Date                    time.Time
	Read, Junk              bool
}

// InsertMessages inserts ms into the folder, skipping existing (folder, uid)
// pairs, and returns the rows actually inserted with IDs filled.
func (s *Store) InsertMessages(folderID int64, ms []Message) ([]Message, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("store: InsertMessages: %w", err)
	}
	defer tx.Rollback()
	var accountID int64
	if err := tx.QueryRow(`SELECT account_id FROM folders WHERE id=?`, folderID).Scan(&accountID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("store: InsertMessages: %w", err)
	}
	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO messages
		(account_id, folder_id, uid, from_name, from_addr, subject, date, read, junk)
		VALUES (?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return nil, fmt.Errorf("store: InsertMessages: %w", err)
	}
	defer stmt.Close()
	var out []Message
	for _, m := range ms {
		res, err := stmt.Exec(accountID, folderID, int64(m.UID), m.FromName, m.FromAddr, m.Subject,
			m.Date.Unix(), m.Read, m.Junk)
		if err != nil {
			return nil, fmt.Errorf("store: InsertMessages: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, fmt.Errorf("store: InsertMessages: %w", err)
		}
		if n == 0 {
			continue
		}
		id, err := res.LastInsertId()
		if err != nil {
			return nil, fmt.Errorf("store: InsertMessages: %w", err)
		}
		m.ID, m.AccountID, m.FolderID = id, accountID, folderID
		m.Date = time.Unix(m.Date.Unix(), 0).UTC()
		out = append(out, m)
	}
	return out, tx.Commit()
}

func (s *Store) FolderUIDs(folderID int64) ([]uint32, error) {
	rows, err := s.db.Query(`SELECT uid FROM messages WHERE folder_id=? ORDER BY uid`, folderID)
	if err != nil {
		return nil, fmt.Errorf("store: FolderUIDs: %w", err)
	}
	defer rows.Close()
	var out []uint32
	for rows.Next() {
		var u int64
		if err := rows.Scan(&u); err != nil {
			return nil, fmt.Errorf("store: FolderUIDs: %w", err)
		}
		out = append(out, uint32(u))
	}
	return out, rows.Err()
}

func (s *Store) DeleteUIDs(folderID int64, uids []uint32) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: DeleteUIDs: %w", err)
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`DELETE FROM messages WHERE folder_id=? AND uid=?`)
	if err != nil {
		return fmt.Errorf("store: DeleteUIDs: %w", err)
	}
	defer stmt.Close()
	for _, u := range uids {
		if _, err := stmt.Exec(folderID, int64(u)); err != nil {
			return fmt.Errorf("store: DeleteUIDs: %w", err)
		}
	}
	return tx.Commit()
}

// TrimFolder keeps only the highest `keep` UIDs of the folder.
func (s *Store) TrimFolder(folderID int64, keep int) error {
	if keep < 0 {
		keep = 0
	}
	_, err := s.db.Exec(`DELETE FROM messages WHERE folder_id=? AND uid NOT IN
		(SELECT uid FROM messages WHERE folder_id=? ORDER BY uid DESC LIMIT ?)`,
		folderID, folderID, keep)
	if err != nil {
		return fmt.Errorf("store: TrimFolder: %w", err)
	}
	return nil
}

type ListedMessage struct {
	Message
	AccountEmail string
	ColorIndex   int
}

const listCols = `m.id, m.account_id, m.folder_id, m.uid, m.from_name, m.from_addr, m.subject,
	m.date, m.read, m.junk, a.email, a.color_index`

func scanListed(r scanner) (ListedMessage, error) {
	var l ListedMessage
	var uid, date int64
	err := r.Scan(&l.ID, &l.AccountID, &l.FolderID, &uid, &l.FromName, &l.FromAddr, &l.Subject,
		&date, &l.Read, &l.Junk, &l.AccountEmail, &l.ColorIndex)
	l.UID = uint32(uid)
	l.Date = time.Unix(date, 0).UTC()
	return l, err
}

// ListMessages lists messages newest first. accountID 0 means all accounts;
// limit <= 0 means no limit.
func (s *Store) ListMessages(accountID int64, limit int) ([]ListedMessage, error) {
	if limit <= 0 {
		limit = -1
	}
	rows, err := s.db.Query(`SELECT `+listCols+` FROM messages m JOIN accounts a ON a.id=m.account_id
		WHERE (?=0 OR m.account_id=?) ORDER BY m.date DESC, m.id DESC LIMIT ?`,
		accountID, accountID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: ListMessages: %w", err)
	}
	defer rows.Close()
	var out []ListedMessage
	for rows.Next() {
		l, err := scanListed(rows)
		if err != nil {
			return nil, fmt.Errorf("store: ListMessages: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) GetMessage(id int64) (ListedMessage, error) {
	l, err := scanListed(s.db.QueryRow(`SELECT `+listCols+` FROM messages m
		JOIN accounts a ON a.id=m.account_id WHERE m.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ListedMessage{}, ErrNotFound
	}
	if err != nil {
		return ListedMessage{}, fmt.Errorf("store: GetMessage: %w", err)
	}
	return l, nil
}

func (s *Store) MarkRead(id int64) error {
	return affected(s.db.Exec(`UPDATE messages SET read=1 WHERE id=?`, id))
}

// UnreadCounts returns unread message counts keyed by account id.
func (s *Store) UnreadCounts() (map[int64]int, error) {
	rows, err := s.db.Query(`SELECT account_id, COUNT(*) FROM messages WHERE read=0 GROUP BY account_id`)
	if err != nil {
		return nil, fmt.Errorf("store: UnreadCounts: %w", err)
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("store: UnreadCounts: %w", err)
		}
		out[id] = n
	}
	return out, rows.Err()
}
