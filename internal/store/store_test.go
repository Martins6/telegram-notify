package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func openTest(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "dir", "notifications.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func mustInsert(t *testing.T, s *Store, account, chatID, message string) int64 {
	t.Helper()
	id, err := s.Insert(account, chatID, message)
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}
	return id
}

func TestOpenCreatesDirAndDB(t *testing.T) {
	s, path := openTest(t)
	if s == nil {
		t.Fatal("Open returned nil store")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected db file at %s: %v", path, err)
	}
	// Idempotent: opening again on the same path must succeed.
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestInsertPending(t *testing.T) {
	s, _ := openTest(t)
	id := mustInsert(t, s, "personal", "12345", "hello world")
	if id <= 0 {
		t.Fatalf("expected positive id, got %d", id)
	}
	n, err := s.ByID(id)
	if err != nil {
		t.Fatalf("ByID: %v", err)
	}
	if n.ID != id {
		t.Errorf("ID = %d, want %d", n.ID, id)
	}
	if n.Account != "personal" || n.ChatID != "12345" || n.Message != "hello world" {
		t.Errorf("unexpected fields: %+v", n)
	}
	if n.Status != StatusPending {
		t.Errorf("Status = %q, want %q", n.Status, StatusPending)
	}
	if n.Attempts != 0 {
		t.Errorf("Attempts = %d, want 0", n.Attempts)
	}
	if n.TelegramMessageID != 0 {
		t.Errorf("TelegramMessageID = %d, want 0", n.TelegramMessageID)
	}
	if n.Error != "" {
		t.Errorf("Error = %q, want empty", n.Error)
	}
	if n.CreatedAt == "" || n.UpdatedAt == "" {
		t.Errorf("expected timestamps, got created=%q updated=%q", n.CreatedAt, n.UpdatedAt)
	}
	if n.CreatedAt != n.UpdatedAt {
		t.Errorf("CreatedAt %q != UpdatedAt %q", n.CreatedAt, n.UpdatedAt)
	}
	if n.SentAt != "" {
		t.Errorf("SentAt = %q, want empty", n.SentAt)
	}
}

func TestMarkSentClearsError(t *testing.T) {
	s, _ := openTest(t)
	id := mustInsert(t, s, "am", "999", "msg")

	if err := s.MarkFailed(id, "boom"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}
	if err := s.MarkSent(id, 4242); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	n, err := s.ByID(id)
	if err != nil {
		t.Fatalf("ByID: %v", err)
	}
	if n.Status != StatusSent {
		t.Errorf("Status = %q, want %q", n.Status, StatusSent)
	}
	if n.Attempts != 2 {
		t.Errorf("Attempts = %d, want 2", n.Attempts)
	}
	if n.TelegramMessageID != 4242 {
		t.Errorf("TelegramMessageID = %d, want 4242", n.TelegramMessageID)
	}
	if n.Error != "" {
		t.Errorf("Error = %q, want cleared", n.Error)
	}
	if n.SentAt == "" {
		t.Errorf("SentAt expected non-empty")
	}
	if n.UpdatedAt == "" {
		t.Errorf("UpdatedAt expected non-empty")
	}
}

func TestMarkSentOnFreshRow(t *testing.T) {
	s, _ := openTest(t)
	id := mustInsert(t, s, "personal", "1", "hi")
	if err := s.MarkSent(id, 7); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	n, err := s.ByID(id)
	if err != nil {
		t.Fatalf("ByID: %v", err)
	}
	if n.Status != StatusSent || n.Attempts != 1 || n.TelegramMessageID != 7 || n.SentAt == "" {
		t.Errorf("unexpected row after MarkSent: %+v", n)
	}
}

func TestMarkFailedIncrementsAttempts(t *testing.T) {
	s, _ := openTest(t)
	id := mustInsert(t, s, "personal", "1", "hi")
	if err := s.MarkFailed(id, "network down"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}
	n, err := s.ByID(id)
	if err != nil {
		t.Fatalf("ByID: %v", err)
	}
	if n.Status != StatusFailed {
		t.Errorf("Status = %q, want %q", n.Status, StatusFailed)
	}
	if n.Attempts != 1 {
		t.Errorf("Attempts = %d, want 1", n.Attempts)
	}
	if n.Error != "network down" {
		t.Errorf("Error = %q, want %q", n.Error, "network down")
	}
	if n.SentAt != "" {
		t.Errorf("SentAt = %q, want empty", n.SentAt)
	}
}

func TestMarkSentThenMarkFailedAttempts(t *testing.T) {
	s, _ := openTest(t)
	id := mustInsert(t, s, "personal", "1", "hi")
	if err := s.MarkSent(id, 10); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	if err := s.MarkFailed(id, "late failure"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}
	n, err := s.ByID(id)
	if err != nil {
		t.Fatalf("ByID: %v", err)
	}
	if n.Attempts != 2 {
		t.Errorf("Attempts = %d, want 2", n.Attempts)
	}
	if n.Status != StatusFailed {
		t.Errorf("Status = %q, want %q", n.Status, StatusFailed)
	}
	if n.Error != "late failure" {
		t.Errorf("Error = %q, want %q", n.Error, "late failure")
	}
}

func TestMarkMissingIDReturnsError(t *testing.T) {
	s, _ := openTest(t)
	if err := s.MarkSent(9999, 1); err == nil {
		t.Error("MarkSent on missing id: expected error")
	}
	if err := s.MarkFailed(9999, "x"); err == nil {
		t.Error("MarkFailed on missing id: expected error")
	}
}

func TestByIDMissing(t *testing.T) {
	s, _ := openTest(t)
	_, err := s.ByID(12345)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}

func TestList(t *testing.T) {
	s, _ := openTest(t)
	id1 := mustInsert(t, s, "a", "1", "m1")
	id2 := mustInsert(t, s, "a", "1", "m2")
	id3 := mustInsert(t, s, "a", "1", "m3")
	if err := s.MarkSent(id2, 22); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	if err := s.MarkFailed(id3, "err"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}

	all, err := s.List("", 0)
	if err != nil {
		t.Fatalf("List all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("List all len = %d, want 3", len(all))
	}
	if all[0].ID != id3 || all[1].ID != id2 || all[2].ID != id1 {
		t.Errorf("List all order = [%d %d %d], want [%d %d %d]", all[0].ID, all[1].ID, all[2].ID, id3, id2, id1)
	}

	sent, err := s.List(StatusSent, 10)
	if err != nil {
		t.Fatalf("List sent: %v", err)
	}
	if len(sent) != 1 || sent[0].ID != id2 {
		t.Errorf("List sent = %+v", sent)
	}

	failed, err := s.List(StatusFailed, 10)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(failed) != 1 || failed[0].ID != id3 {
		t.Errorf("List failed = %+v", failed)
	}

	limited, err := s.List("", 2)
	if err != nil {
		t.Fatalf("List limited: %v", err)
	}
	if len(limited) != 2 || limited[0].ID != id3 || limited[1].ID != id2 {
		t.Errorf("List limit 2 = %+v", limited)
	}
}

func TestListDefaultLimit(t *testing.T) {
	s, _ := openTest(t)
	const total = 25
	for i := 0; i < total; i++ {
		mustInsert(t, s, "a", "1", fmt.Sprintf("m%d", i))
	}
	for _, limit := range []int{0, -1} {
		list, err := s.List("", limit)
		if err != nil {
			t.Fatalf("List limit %d: %v", limit, err)
		}
		if len(list) != 20 {
			t.Errorf("List limit %d len = %d, want 20", limit, len(list))
		}
		if list[0].ID != int64(total) || list[19].ID != int64(total-19) {
			t.Errorf("List limit %d ids: first=%d last=%d", limit, list[0].ID, list[19].ID)
		}
	}
}

func TestRetryableAndPending(t *testing.T) {
	s, _ := openTest(t)
	id1 := mustInsert(t, s, "a", "1", "pending-1")
	id2 := mustInsert(t, s, "a", "1", "sent")
	id3 := mustInsert(t, s, "a", "1", "failed")
	id4 := mustInsert(t, s, "a", "1", "pending-2")
	id5 := mustInsert(t, s, "a", "1", "failed-2")
	if err := s.MarkSent(id2, 2); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	if err := s.MarkFailed(id3, "e"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}
	if err := s.MarkFailed(id5, "e"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}

	retry, err := s.Retryable()
	if err != nil {
		t.Fatalf("Retryable: %v", err)
	}
	wantRetry := []int64{id1, id3, id4, id5}
	if len(retry) != len(wantRetry) {
		t.Fatalf("Retryable len = %d, want %d: %+v", len(retry), len(wantRetry), retry)
	}
	for i, want := range wantRetry {
		if retry[i].ID != want {
			t.Errorf("Retryable[%d].ID = %d, want %d", i, retry[i].ID, want)
		}
	}

	pending, err := s.Pending()
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	wantPending := []int64{id1, id4}
	if len(pending) != len(wantPending) {
		t.Fatalf("Pending len = %d, want %d: %+v", len(pending), len(wantPending), pending)
	}
	for i, want := range wantPending {
		if pending[i].ID != want {
			t.Errorf("Pending[%d].ID = %d, want %d", i, pending[i].ID, want)
		}
		if pending[i].Status != StatusPending {
			t.Errorf("Pending[%d].Status = %q", i, pending[i].Status)
		}
	}
}

func TestRetryableEmpty(t *testing.T) {
	s, _ := openTest(t)
	retry, err := s.Retryable()
	if err != nil {
		t.Fatalf("Retryable: %v", err)
	}
	if len(retry) != 0 {
		t.Errorf("Retryable on empty store = %+v, want empty", retry)
	}
	pending, err := s.Pending()
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(pending) != 0 {
		t.Errorf("Pending on empty store = %+v, want empty", pending)
	}
	list, err := s.List("", 0)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("List on empty store = %+v, want empty", list)
	}
}

func TestReopenKeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db", "notifications.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	id := mustInsert(t, s, "personal", "777", "persisted message")
	if err := s.MarkSent(id, 888); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	defer s2.Close()

	n, err := s2.ByID(id)
	if err != nil {
		t.Fatalf("ByID after reopen: %v", err)
	}
	if n.Message != "persisted message" || n.Status != StatusSent || n.TelegramMessageID != 888 || n.Attempts != 1 {
		t.Errorf("unexpected row after reopen: %+v", n)
	}
}
