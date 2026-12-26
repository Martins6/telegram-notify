package notify

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Martins6/telegram-notify/internal/config"
	"github.com/Martins6/telegram-notify/internal/store"
)

type sendCall struct {
	token  string
	chatID string
	text   string
}

type fakeSender struct {
	calls []sendCall
	fn    func(n int) (int64, error)
}

func (f *fakeSender) Send(_ context.Context, token, chatID, text string) (int64, error) {
	n := len(f.calls)
	f.calls = append(f.calls, sendCall{token: token, chatID: chatID, text: text})
	if f.fn != nil {
		return f.fn(n)
	}
	return int64(100 + n), nil
}

const testTOML = `
default_account = "default"

[accounts.default]
token = "111:default-token"
chat_id = 8347582793

[accounts.work]
token = "222:work-token"
chat_id = "-1001234567890"
`

func clearNotifyEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, config.EnvPrefix) {
			t.Setenv(name, "")
		}
	}
}

func newTestService(t *testing.T) (*Service, *store.Store, *fakeSender) {
	t.Helper()
	clearNotifyEnv(t)

	dir := t.TempDir()
	t.Setenv("TELEGRAM_NOTIFY_HOME", dir)
	if err := os.WriteFile(filepath.Join(dir, config.ConfigFileName), []byte(testTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sender := &fakeSender{}
	return &Service{Cfg: cfg, Store: st, Sender: sender}, st, sender
}

func TestSendDefaultAccount(t *testing.T) {
	svc, st, sender := newTestService(t)

	res, err := svc.Send(context.Background(), "", "hello default")
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	n := res.Notification
	if n.ID == 0 || n.Account != "default" || n.ChatID != "8347582793" {
		t.Errorf("notification = %+v", n)
	}
	if n.Status != store.StatusSent || n.Attempts != 1 || n.TelegramMessageID != 100 {
		t.Errorf("notification = %+v, want sent attempts=1 message_id=100", n)
	}
	if len(sender.calls) != 1 {
		t.Fatalf("sender calls = %d, want 1", len(sender.calls))
	}
	call := sender.calls[0]
	if call.token != "111:default-token" || call.chatID != "8347582793" || call.text != "hello default" {
		t.Errorf("call = %+v", call)
	}

	row, err := st.ByID(n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != store.StatusSent || row.TelegramMessageID != 100 || row.Attempts != 1 || row.Error != "" {
		t.Errorf("stored row = %+v", row)
	}
}

func TestSendNamedAccount(t *testing.T) {
	svc, _, sender := newTestService(t)

	res, err := svc.Send(context.Background(), "work", "deploy is live")
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if res.Notification.Account != "work" {
		t.Errorf("account = %q, want work", res.Notification.Account)
	}
	if len(sender.calls) != 1 || sender.calls[0].token != "222:work-token" || sender.calls[0].chatID != "-1001234567890" {
		t.Errorf("calls = %+v", sender.calls)
	}
}

func TestSendUnknownAccount(t *testing.T) {
	svc, st, sender := newTestService(t)

	_, err := svc.Send(context.Background(), "nope", "hi")
	if err == nil || !strings.Contains(err.Error(), "unknown account") {
		t.Fatalf("err = %v, want unknown account", err)
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender was called %d times, want 0", len(sender.calls))
	}
	rows, err := st.List("", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Errorf("rows = %d, want 0 (nothing recorded before validation)", len(rows))
	}
}

func TestSendValidation(t *testing.T) {
	svc, _, sender := newTestService(t)

	if _, err := svc.Send(context.Background(), "", "   "); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("empty message err = %v", err)
	}
	tooLong := strings.Repeat("a", MaxMessageLen+1)
	if _, err := svc.Send(context.Background(), "", tooLong); err == nil || !strings.Contains(err.Error(), "4096") {
		t.Errorf("too long err = %v", err)
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender was called for invalid input")
	}

	// Exactly at the limit is accepted.
	okMessage := strings.Repeat("b", MaxMessageLen)
	if _, err := svc.Send(context.Background(), "", okMessage); err != nil {
		t.Errorf("max length message: %v", err)
	}

	// Runes, not bytes: 4096 multibyte characters is fine.
	multibyte := strings.Repeat("é", MaxMessageLen)
	if _, err := svc.Send(context.Background(), "", multibyte); err != nil {
		t.Errorf("multibyte max length message: %v", err)
	}
}

func TestSendFailureIsRecordedAndRetryRecovers(t *testing.T) {
	svc, st, sender := newTestService(t)

	apiErr := errors.New("telegram api error 500: boom")
	sender.fn = func(n int) (int64, error) {
		if n == 0 {
			return 0, apiErr
		}
		return 777, nil
	}

	res, err := svc.Send(context.Background(), "", "will fail")
	if err == nil || !errors.Is(err, apiErr) {
		t.Fatalf("err = %v, want %v", err, apiErr)
	}
	if res == nil || res.Notification.ID == 0 {
		t.Fatalf("result = %+v, want recorded notification", res)
	}
	if res.Notification.Status != store.StatusFailed || res.Notification.Attempts != 1 {
		t.Errorf("notification = %+v", res.Notification)
	}

	id := res.Notification.ID
	row, err := st.ByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != store.StatusFailed || row.Attempts != 1 || !strings.Contains(row.Error, "boom") {
		t.Errorf("stored row = %+v", row)
	}

	retryRes, err := svc.Retry(context.Background(), 0)
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if retryRes.Failed != 0 || len(retryRes.Rows) != 1 {
		t.Fatalf("retry result = %+v", retryRes)
	}
	if got := retryRes.Rows[0]; got.ID != id || got.Status != store.StatusSent || got.Attempts != 2 || got.TelegramMessageID != 777 {
		t.Errorf("retried row = %+v", got)
	}

	row, err = st.ByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != store.StatusSent || row.Attempts != 2 || row.Error != "" || row.SentAt == "" {
		t.Errorf("stored row after retry = %+v", row)
	}
}

func TestRetrySpecificID(t *testing.T) {
	svc, _, sender := newTestService(t)

	sender.fn = func(n int) (int64, error) {
		if n == 0 {
			return 0, errors.New("temporary")
		}
		return 555, nil
	}
	res, err := svc.Send(context.Background(), "", "one")
	if err == nil {
		t.Fatal("want send error")
	}
	id := res.Notification.ID

	retryRes, err := svc.Retry(context.Background(), id)
	if err != nil {
		t.Fatalf("Retry(id): %v", err)
	}
	if len(retryRes.Rows) != 1 || retryRes.Rows[0].Status != store.StatusSent || retryRes.Rows[0].TelegramMessageID != 555 {
		t.Errorf("retry result = %+v", retryRes.Rows)
	}

	// Retrying an already-sent row explicitly is refused.
	if _, err := svc.Retry(context.Background(), id); err == nil || !strings.Contains(err.Error(), "already sent") {
		t.Errorf("retry sent row err = %v, want already sent", err)
	}
}

func TestRetryMissingID(t *testing.T) {
	svc, _, _ := newTestService(t)

	if _, err := svc.Retry(context.Background(), 4242); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}
}

func TestRetryNothingToDo(t *testing.T) {
	svc, _, _ := newTestService(t)

	res, err := svc.Retry(context.Background(), 0)
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if len(res.Rows) != 0 || res.Failed != 0 {
		t.Errorf("result = %+v, want empty", res)
	}
}

func TestRetryKeepsFailingRowsFailed(t *testing.T) {
	svc, st, sender := newTestService(t)

	sender.fn = func(int) (int64, error) { return 0, errors.New("still down") }
	res, err := svc.Send(context.Background(), "", "doomed")
	if err == nil {
		t.Fatal("want send error")
	}

	retryRes, err := svc.Retry(context.Background(), 0)
	if err == nil {
		t.Fatal("want retry error")
	}
	if retryRes.Failed != 1 {
		t.Errorf("Failed = %d, want 1", retryRes.Failed)
	}
	row, err := st.ByID(res.Notification.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != store.StatusFailed || row.Attempts != 2 {
		t.Errorf("row = %+v, want failed attempts=2", row)
	}
}

func TestPendingRowsAreFlushedBeforeSend(t *testing.T) {
	svc, st, sender := newTestService(t)

	// Simulate a crash: a row left pending for the work account.
	staleID, err := st.Insert("work", "-1001234567890", "stale message")
	if err != nil {
		t.Fatal(err)
	}

	res, err := svc.Send(context.Background(), "", "fresh message")
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(res.Flushed) != 1 {
		t.Fatalf("flushed = %d, want 1", len(res.Flushed))
	}
	if f := res.Flushed[0]; f.ID != staleID || f.Status != store.StatusSent || f.Attempts != 1 {
		t.Errorf("flushed row = %+v", f)
	}
	if len(sender.calls) != 2 {
		t.Fatalf("calls = %d, want 2 (flush then send)", len(sender.calls))
	}
	if sender.calls[0].text != "stale message" || sender.calls[0].token != "222:work-token" {
		t.Errorf("first call = %+v, want the stale row for work", sender.calls[0])
	}
	if sender.calls[1].text != "fresh message" || sender.calls[1].token != "111:default-token" {
		t.Errorf("second call = %+v, want the fresh message for default", sender.calls[1])
	}

	row, err := st.ByID(staleID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != store.StatusSent {
		t.Errorf("stale row after flush = %+v", row)
	}
}

func TestFlushFailsForUnknownAccountButSendContinues(t *testing.T) {
	svc, st, sender := newTestService(t)

	ghostID, err := st.Insert("ghost", "1", "from a removed account")
	if err != nil {
		t.Fatal(err)
	}

	res, err := svc.Send(context.Background(), "", "still goes out")
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(res.Flushed) != 1 || res.Flushed[0].Status != store.StatusFailed {
		t.Fatalf("flushed = %+v, want one failed row", res.Flushed)
	}
	if !strings.Contains(res.Flushed[0].Error, "unknown account") {
		t.Errorf("flush error = %q", res.Flushed[0].Error)
	}
	if len(sender.calls) != 1 || sender.calls[0].text != "still goes out" {
		t.Errorf("calls = %+v, want only the new message", sender.calls)
	}
	row, err := st.ByID(ghostID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != store.StatusFailed || !strings.Contains(row.Error, "unknown account") {
		t.Errorf("ghost row = %+v", row)
	}
}

func TestRetryOnRemovedAccountFails(t *testing.T) {
	svc, st, sender := newTestService(t)

	id, err := st.Insert("ghost", "1", "orphan")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkFailed(id, "first failure"); err != nil {
		t.Fatal(err)
	}

	res, err := svc.Retry(context.Background(), 0)
	if err == nil || !strings.Contains(err.Error(), "unknown account") {
		t.Fatalf("err = %v, want unknown account", err)
	}
	if res.Failed != 1 {
		t.Errorf("Failed = %d, want 1", res.Failed)
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender called %d times, want 0", len(sender.calls))
	}
	row, err := st.ByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != store.StatusFailed || row.Attempts != 2 || !strings.Contains(row.Error, "unknown account") {
		t.Errorf("row = %+v", row)
	}
}
