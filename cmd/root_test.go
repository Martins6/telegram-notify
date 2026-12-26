package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Martins6/telegram-notify/internal/config"
)

const cmdTestTOML = `
default_account = "default"

[accounts.default]
token = "111:default-token"
chat_id = 8347582793

[accounts.work]
token = "222:work-token"
chat_id = "-1001234567890"
`

// setupHome points TELEGRAM_NOTIFY_HOME at a temp dir with a config file and
// returns that dir. Any TELEGRAM_NOTIFY_* variable from the shell is blanked.
func setupHome(t *testing.T, toml string) string {
	t.Helper()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, config.EnvPrefix) {
			t.Setenv(name, "")
		}
	}
	dir := t.TempDir()
	t.Setenv("TELEGRAM_NOTIFY_HOME", dir)
	if toml != "" {
		if err := os.WriteFile(filepath.Join(dir, config.ConfigFileName), []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// run executes the command tree with args and returns stdout+stderr and error.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	root := NewRootCmd()
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs(args)
	err := root.Execute()
	return buf.String(), err
}

func TestParseSendArgs(t *testing.T) {
	account, message := parseSendArgs([]string{"hello"})
	if account != "" || message != "hello" {
		t.Errorf("1 arg = (%q, %q), want (\"\", hello)", account, message)
	}
	account, message = parseSendArgs([]string{"work", "deploy is live"})
	if account != "work" || message != "deploy is live" {
		t.Errorf("2 args = (%q, %q)", account, message)
	}
}

func TestAccountsCommand(t *testing.T) {
	setupHome(t, cmdTestTOML)

	out, err := run(t, "accounts")
	if err != nil {
		t.Fatalf("accounts: %v\n%s", err, out)
	}
	for _, want := range []string{"NAME", "default", "work", "8347582793", "-1001234567890", "toml"} {
		if !strings.Contains(out, want) {
			t.Errorf("accounts output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "default-token") || strings.Contains(out, "work-token") {
		t.Errorf("accounts output leaked a token:\n%s", out)
	}
	if !strings.Contains(out, "111:***") {
		t.Errorf("accounts output missing redacted token:\n%s", out)
	}
}

func TestAccountsCommandNoConfig(t *testing.T) {
	setupHome(t, "")

	out, err := run(t, "accounts")
	if err != nil {
		t.Fatalf("accounts: %v", err)
	}
	if !strings.Contains(out, "no accounts configured") {
		t.Errorf("output = %q", out)
	}
}

func TestConfigPathCommand(t *testing.T) {
	dir := setupHome(t, cmdTestTOML)

	out, err := run(t, "config", "path")
	if err != nil {
		t.Fatalf("config path: %v", err)
	}
	if !strings.Contains(out, dir) {
		t.Errorf("output does not mention config dir %q:\n%s", dir, out)
	}
	if !strings.Contains(out, "config.toml (found)") {
		t.Errorf("output missing found state:\n%s", out)
	}
	if !strings.Contains(out, "notifications.db") {
		t.Errorf("output missing database path:\n%s", out)
	}
}

func TestVersionCommand(t *testing.T) {
	setupHome(t, "")

	out, err := run(t, "version")
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if !strings.Contains(out, "telegram-notify") {
		t.Errorf("version output = %q", out)
	}
}

func TestLogCommandEmpty(t *testing.T) {
	setupHome(t, cmdTestTOML)

	out, err := run(t, "log")
	if err != nil {
		t.Fatalf("log: %v", err)
	}
	if !strings.Contains(out, "no notifications") {
		t.Errorf("output = %q", out)
	}

	out, err = run(t, "log", "--json")
	if err != nil {
		t.Fatalf("log --json: %v", err)
	}
	if !strings.Contains(out, "[]") {
		t.Errorf("json output = %q", out)
	}
}

func TestLogRejectsBadStatus(t *testing.T) {
	setupHome(t, cmdTestTOML)

	if _, err := run(t, "log", "--status", "bogus"); err == nil {
		t.Error("want error for invalid --status")
	}
}

func TestRetryNothingToRetry(t *testing.T) {
	setupHome(t, cmdTestTOML)

	out, err := run(t, "retry")
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if !strings.Contains(out, "nothing to retry") {
		t.Errorf("output = %q", out)
	}
}

func TestRetryRejectsBadID(t *testing.T) {
	setupHome(t, cmdTestTOML)

	for _, id := range []string{"abc", "0", "-3"} {
		if _, err := run(t, "retry", id); err == nil {
			t.Errorf("retry %q: want error", id)
		}
	}
}

func TestSendRequiresArgs(t *testing.T) {
	setupHome(t, cmdTestTOML)

	if _, err := run(t); err == nil {
		t.Error("want error with no args")
	}
	if _, err := run(t, "a", "b", "c"); err == nil {
		t.Error("want error with three args")
	}
}

func TestSendUnknownAccountFails(t *testing.T) {
	setupHome(t, cmdTestTOML)

	_, err := run(t, "nope", "hello")
	if err == nil || !strings.Contains(err.Error(), "unknown account") {
		t.Errorf("err = %v, want unknown account", err)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("short", 60); got != "short" {
		t.Errorf("truncate short = %q", got)
	}
	if got := truncate("a\nb", 60); got != "a b" {
		t.Errorf("truncate newline = %q", got)
	}
	if got := truncate(strings.Repeat("x", 100), 10); len([]rune(got)) != 10 || !strings.HasSuffix(got, "...") {
		t.Errorf("truncate long = %q", got)
	}
}
