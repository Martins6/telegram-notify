// Package store persists every notification attempt in sqlite.
//
// CONTRACT (implemented by the store task): keep these exported signatures
// stable — cmd/ and internal/notify depend on them.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Status values stored in the notifications.status column.
const (
	StatusPending = "pending"
	StatusSent    = "sent"
	StatusFailed  = "failed"
)

// Notification is one row of the notifications table.
type Notification struct {
	ID                int64
	Account           string
	ChatID            string
	Message           string
	Status            string
	Attempts          int
	TelegramMessageID int64
	Error             string
	CreatedAt         string
	UpdatedAt         string
	SentAt            string
}

// Store wraps the sqlite database.
type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS notifications (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  account TEXT NOT NULL,
  chat_id TEXT NOT NULL,
  message TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  attempts INTEGER NOT NULL DEFAULT 0,
  telegram_message_id INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  sent_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_notifications_status ON notifications(status);
`

const selectColumns = `id, account, chat_id, message, status, attempts, telegram_message_id, error, created_at, updated_at, sent_at`

// scanner is implemented by both *sql.Row and *sql.Rows.
type scanner interface {
	Scan(dest ...any) error
}

func scanNotification(sc scanner) (*Notification, error) {
	var n Notification
	err := sc.Scan(
		&n.ID,
		&n.Account,
		&n.ChatID,
		&n.Message,
		&n.Status,
		&n.Attempts,
		&n.TelegramMessageID,
		&n.Error,
		&n.CreatedAt,
		&n.UpdatedAt,
		&n.SentAt,
	)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// dsn builds a sqlite file URI for path with busy_timeout and WAL enabled so
// concurrent CLI invocations do not fail.
func dsn(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("store.Open: resolve path: %w", err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	q := u.Query()
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Open opens (creating if needed) the sqlite database at path, creates the
// schema, and returns a Store. The parent directory is created when missing.
// The DSN should set busy_timeout so concurrent invocations do not fail.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("store.Open: create dir: %w", err)
	}

	dsnStr, err := dsn(path)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dsnStr)
	if err != nil {
		return nil, fmt.Errorf("store.Open: open db: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("store.Open: create schema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the underlying database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Insert records a new notification in status "pending" with 0 attempts and
// returns its id.
func (s *Store) Insert(account, chatID, message string) (int64, error) {
	ts := now()
	res, err := s.db.Exec(
		`INSERT INTO notifications (account, chat_id, message, status, attempts, created_at, updated_at) VALUES (?, ?, ?, ?, 0, ?, ?)`,
		account, chatID, message, StatusPending, ts, ts,
	)
	if err != nil {
		return 0, fmt.Errorf("store.Insert: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store.Insert: last insert id: %w", err)
	}
	return id, nil
}

func checkUpdated(res sql.Result, id int64, op string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store.%s: rows affected: %w", op, err)
	}
	if n == 0 {
		return fmt.Errorf("notification %d not found", id)
	}
	return nil
}

// MarkSent sets status=sent, increments attempts, sets sent_at/updated_at and
// stores the Telegram message id.
func (s *Store) MarkSent(id int64, telegramMessageID int64) error {
	ts := now()
	res, err := s.db.Exec(
		`UPDATE notifications SET status = ?, attempts = attempts + 1, sent_at = ?, updated_at = ?, telegram_message_id = ?, "error" = '' WHERE id = ?`,
		StatusSent, ts, ts, telegramMessageID, id,
	)
	if err != nil {
		return fmt.Errorf("store.MarkSent: %w", err)
	}
	return checkUpdated(res, id, "MarkSent")
}

// MarkFailed sets status=failed, increments attempts, records the error text
// and updates updated_at.
func (s *Store) MarkFailed(id int64, errText string) error {
	ts := now()
	res, err := s.db.Exec(
		`UPDATE notifications SET status = ?, attempts = attempts + 1, "error" = ?, updated_at = ? WHERE id = ?`,
		StatusFailed, errText, ts, id,
	)
	if err != nil {
		return fmt.Errorf("store.MarkFailed: %w", err)
	}
	return checkUpdated(res, id, "MarkFailed")
}

// ByID returns a single notification. sql.ErrNoRows propagates when missing.
func (s *Store) ByID(id int64) (*Notification, error) {
	row := s.db.QueryRow(`SELECT `+selectColumns+` FROM notifications WHERE id = ?`, id)
	n, err := scanNotification(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		return nil, fmt.Errorf("store.ByID: %w", err)
	}
	return n, nil
}

func (s *Store) queryNotifications(query string, args ...any) ([]Notification, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Notification{}
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// List returns notifications ordered by id DESC. An empty status means all
// statuses. limit <= 0 defaults to 20.
func (s *Store) List(status string, limit int) ([]Notification, error) {
	if limit <= 0 {
		limit = 20
	}
	var (
		list []Notification
		err  error
	)
	if strings.TrimSpace(status) == "" {
		list, err = s.queryNotifications(`SELECT `+selectColumns+` FROM notifications ORDER BY id DESC LIMIT ?`, limit)
	} else {
		list, err = s.queryNotifications(`SELECT `+selectColumns+` FROM notifications WHERE status = ? ORDER BY id DESC LIMIT ?`, status, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("store.List: %w", err)
	}
	return list, nil
}

// Retryable returns failed and pending rows ordered by id ASC.
func (s *Store) Retryable() ([]Notification, error) {
	list, err := s.queryNotifications(`SELECT `+selectColumns+` FROM notifications WHERE status IN (?, ?) ORDER BY id ASC`, StatusFailed, StatusPending)
	if err != nil {
		return nil, fmt.Errorf("store.Retryable: %w", err)
	}
	return list, nil
}

// Pending returns rows still in status "pending" ordered by id ASC.
func (s *Store) Pending() ([]Notification, error) {
	list, err := s.queryNotifications(`SELECT `+selectColumns+` FROM notifications WHERE status = ? ORDER BY id ASC`, StatusPending)
	if err != nil {
		return nil, fmt.Errorf("store.Pending: %w", err)
	}
	return list, nil
}

// now is the timestamp format helper: UTC RFC3339 (second resolution).
func now() string { return time.Now().UTC().Format(time.RFC3339) }
