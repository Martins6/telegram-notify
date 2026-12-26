// Package notify orchestrates the send path: resolve the account, record the
// attempt in sqlite, call Telegram, and update the row.
package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Martins6/telegram-notify/internal/config"
	"github.com/Martins6/telegram-notify/internal/store"
)

// MaxMessageLen is Telegram's maximum text length for a message.
const MaxMessageLen = 4096

// Sender sends one text message and returns the Telegram message id.
// *telegram.Client satisfies it; tests use a fake.
type Sender interface {
	Send(ctx context.Context, token, chatID, text string) (int64, error)
}

// Service keeps the pieces needed to send and retry notifications.
type Service struct {
	Cfg    *config.Config
	Store  *store.Store
	Sender Sender
}

// Result describes one Send call.
type Result struct {
	// Notification is the row that was created for the new message.
	Notification store.Notification
	// Flushed are previously pending rows that were re-attempted first.
	Flushed []store.Notification
}

// RetryResult describes one Retry call.
type RetryResult struct {
	Rows   []store.Notification
	Failed int
}

// ValidateMessage checks the message can be sent at all.
func ValidateMessage(message string) error {
	if strings.TrimSpace(message) == "" {
		return errors.New("message is empty")
	}
	if n := utf8.RuneCountInString(message); n > MaxMessageLen {
		return fmt.Errorf("message is too long: %d characters (Telegram limit is %d)", n, MaxMessageLen)
	}
	return nil
}

// Send delivers message to account ("" selects the default account).
//
// It first flushes any notification left in status "pending" from an earlier
// interrupted run. The new message is inserted as pending, then sent. On
// failure the row is marked failed and the send error is returned together
// with the Result (so callers can show the row id for a later retry).
func (s *Service) Send(ctx context.Context, account, message string) (*Result, error) {
	if err := ValidateMessage(message); err != nil {
		return nil, err
	}
	acc, err := s.Cfg.Resolve(account)
	if err != nil {
		return nil, err
	}

	res := &Result{Flushed: s.flushPending(ctx)}

	id, err := s.Store.Insert(acc.Name, acc.ChatID, message)
	if err != nil {
		return res, fmt.Errorf("record notification: %w", err)
	}
	row := store.Notification{
		ID:      id,
		Account: acc.Name,
		ChatID:  acc.ChatID,
		Message: message,
		Status:  store.StatusPending,
	}

	updated, sendErr := s.attempt(ctx, row)
	res.Notification = updated
	return res, sendErr
}

// Retry re-attempts one notification (id > 0) or, when id == 0, every failed
// and pending notification. A row that is already sent is refused for an
// explicit id. The returned error is non-nil when any row still failed.
func (s *Service) Retry(ctx context.Context, id int64) (*RetryResult, error) {
	var rows []store.Notification
	if id > 0 {
		row, err := s.Store.ByID(id)
		if err != nil {
			return nil, err
		}
		if row.Status == store.StatusSent {
			return nil, fmt.Errorf("notification %d was already sent (telegram_message_id=%d)", row.ID, row.TelegramMessageID)
		}
		rows = []store.Notification{*row}
	} else {
		r, err := s.Store.Retryable()
		if err != nil {
			return nil, err
		}
		rows = r
	}

	res := &RetryResult{}
	var lastErr error
	for _, row := range rows {
		updated, err := s.attempt(ctx, row)
		res.Rows = append(res.Rows, updated)
		if err != nil {
			res.Failed++
			lastErr = err
		}
	}
	if res.Failed > 0 {
		if lastErr == nil {
			lastErr = fmt.Errorf("%d notification(s) still failed", res.Failed)
		}
		return res, fmt.Errorf("%d of %d retry(s) failed, last error: %w", res.Failed, len(res.Rows), lastErr)
	}
	return res, nil
}

// flushPending re-attempts rows still in status pending (crash leftovers).
// Failures are recorded on the rows and never abort the caller's send.
func (s *Service) flushPending(ctx context.Context) []store.Notification {
	pending, err := s.Store.Pending()
	if err != nil || len(pending) == 0 {
		return nil
	}
	out := make([]store.Notification, 0, len(pending))
	for _, row := range pending {
		updated, _ := s.attempt(ctx, row)
		out = append(out, updated)
	}
	return out
}

// attempt resolves the row's account, sends the row's message and records the
// outcome. The returned Notification reflects the new status.
func (s *Service) attempt(ctx context.Context, row store.Notification) (store.Notification, error) {
	updated := row
	updated.Attempts++

	acc, err := s.Cfg.Resolve(row.Account)
	if err != nil {
		return s.fail(updated, fmt.Errorf("unknown account: %w", err))
	}

	messageID, sendErr := s.Sender.Send(ctx, acc.Token, acc.ChatID, row.Message)
	if sendErr != nil {
		return s.fail(updated, sendErr)
	}

	if err := s.Store.MarkSent(row.ID, messageID); err != nil {
		return updated, fmt.Errorf("mark notification %d sent: %w", row.ID, err)
	}
	updated.Status = store.StatusSent
	updated.TelegramMessageID = messageID
	updated.Error = ""
	return updated, nil
}

func (s *Service) fail(updated store.Notification, cause error) (store.Notification, error) {
	if err := s.Store.MarkFailed(updated.ID, cause.Error()); err != nil {
		return updated, fmt.Errorf("%v (and recording the failure failed: %v)", cause, err)
	}
	updated.Status = store.StatusFailed
	updated.Error = cause.Error()
	return updated, cause
}
