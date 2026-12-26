package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// clearNotifyEnv blanks every TELEGRAM_NOTIFY_* variable for the duration of
// the test so the developer's shell cannot influence results.
func clearNotifyEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, EnvPrefix) {
			t.Setenv(name, "")
		}
	}
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

const sampleTOML = `
default_account = "work"

[accounts.work]
token = "111:work-token"
chat_id = "-1001234567890"

[accounts.default]
token = "222:default-token"
chat_id = 8347582793
`

func TestLoadFromFile(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, sampleTOML)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.DefaultAccount != "work" {
		t.Errorf("DefaultAccount = %q, want work", cfg.DefaultAccount)
	}
	if got := len(cfg.Accounts); got != 2 {
		t.Fatalf("accounts = %d, want 2", got)
	}
	if a := cfg.Accounts["default"]; a.ChatID != "8347582793" || a.Token != "222:default-token" || a.Source != "toml" {
		t.Errorf("default account = %+v", a)
	}
	if a := cfg.Accounts["work"]; a.ChatID != "-1001234567890" || a.Source != "toml" {
		t.Errorf("work account = %+v", a)
	}
}

func TestMissingFileIsEmptyConfig(t *testing.T) {
	clearNotifyEnv(t)

	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultAccount != "default" {
		t.Errorf("DefaultAccount = %q, want default", cfg.DefaultAccount)
	}
	if len(cfg.Accounts) != 0 {
		t.Errorf("accounts = %v, want none", cfg.Accounts)
	}
}

func TestUnknownKeyIsRejected(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, "default_account = \"default\"\nbogus = 1\n")
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "unknown key") {
		t.Fatalf("err = %v, want unknown key error", err)
	}
}

func TestInvalidChatIDType(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, "[accounts.default]\ntoken = \"x:y\"\nchat_id = 1.5\n")
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "chat_id") {
		t.Fatalf("err = %v, want chat_id type error", err)
	}
}

func TestEnvOverridesExistingAccount(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, sampleTOML)
	t.Setenv("TELEGRAM_NOTIFY_WORK_TOKEN", "999:env-token")
	t.Setenv("TELEGRAM_NOTIFY_WORK_CHAT_ID", "-100999")

	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Accounts["work"]
	if a.Token != "999:env-token" || a.ChatID != "-100999" {
		t.Errorf("work account = %+v, want env values", a)
	}
	if a.Source != "toml+env" {
		t.Errorf("Source = %q, want toml+env", a.Source)
	}
}

func TestEnvOverridesSingleFieldOnly(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, sampleTOML)
	t.Setenv("TELEGRAM_NOTIFY_DEFAULT_CHAT_ID", "-100555")

	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Accounts["default"]
	if a.ChatID != "-100555" {
		t.Errorf("ChatID = %q, want env override", a.ChatID)
	}
	if a.Token != "222:default-token" {
		t.Errorf("Token = %q, want TOML value preserved", a.Token)
	}
}

func TestEnvOnlyAccount(t *testing.T) {
	clearNotifyEnv(t)

	dir := t.TempDir()
	t.Setenv("TELEGRAM_NOTIFY_ALERTS_TOKEN", "333:alerts-token")
	t.Setenv("TELEGRAM_NOTIFY_ALERTS_CHAT_ID", "42")

	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := cfg.Accounts["alerts"]
	if !ok {
		t.Fatalf("accounts = %v, want env-only account alerts", cfg.Accounts)
	}
	if a.Token != "333:alerts-token" || a.ChatID != "42" || a.Source != "env" {
		t.Errorf("alerts account = %+v", a)
	}
}

func TestEnvNameNormalisationMatchesDashedTOMLName(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, `
[accounts.work-alerts]
token = "111:toml"
chat_id = "1"
`)
	t.Setenv("TELEGRAM_NOTIFY_WORK_ALERTS_TOKEN", "222:env")

	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Accounts) != 1 {
		t.Fatalf("accounts = %v, want only the TOML account", cfg.Accounts)
	}
	a := cfg.Accounts["work-alerts"]
	if a.Token != "222:env" || a.Source != "toml+env" {
		t.Errorf("work-alerts = %+v, want env token override on the TOML account", a)
	}
}

func TestEmptyEnvVarDoesNotWipeTOML(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, sampleTOML)
	t.Setenv("TELEGRAM_NOTIFY_WORK_TOKEN", "   ")

	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Accounts["work"].Token; got != "111:work-token" {
		t.Errorf("Token = %q, want TOML value preserved", got)
	}
}

func TestDefaultAccountFromEnv(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, sampleTOML)
	t.Setenv("TELEGRAM_NOTIFY_DEFAULT_ACCOUNT", "default")

	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultAccount != "default" {
		t.Errorf("DefaultAccount = %q, want env override default", cfg.DefaultAccount)
	}
}

func TestResolve(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, sampleTOML)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}

	acc, err := cfg.Resolve("")
	if err != nil {
		t.Fatalf("Resolve default: %v", err)
	}
	if acc.Name != "work" {
		t.Errorf("Resolve(\"\") = %q, want work", acc.Name)
	}

	if _, err := cfg.Resolve("default"); err != nil {
		t.Errorf("Resolve named: %v", err)
	}

	_, err = cfg.Resolve("nope")
	if err == nil || !strings.Contains(err.Error(), "unknown account") || !strings.Contains(err.Error(), "default, work") {
		t.Errorf("Resolve unknown err = %v", err)
	}
}

func TestResolveIncompleteAccount(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, "[accounts.default]\ntoken = \"111:tok\"\n")
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Resolve("default"); err == nil || !strings.Contains(err.Error(), "no chat_id") {
		t.Errorf("err = %v, want missing chat_id error", err)
	}

	dir2 := writeConfig(t, "[accounts.default]\nchat_id = \"1\"\n")
	cfg2, err := Load(dir2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg2.Resolve("default"); err == nil || !strings.Contains(err.Error(), "no token") {
		t.Errorf("err = %v, want missing token error", err)
	}
}

func TestListIsSorted(t *testing.T) {
	clearNotifyEnv(t)

	cfg, err := Load(writeConfig(t, sampleTOML))
	if err != nil {
		t.Fatal(err)
	}
	list := cfg.List()
	if len(list) != 2 || list[0].Name != "default" || list[1].Name != "work" {
		t.Errorf("List() = %v, want [default work]", list)
	}
}

func TestDBPath(t *testing.T) {
	clearNotifyEnv(t)

	dir := writeConfig(t, sampleTOML)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cfg.DBPath(), filepath.Join(dir, DBFileName); got != want {
		t.Errorf("DBPath() = %q, want %q", got, want)
	}

	t.Setenv("TELEGRAM_NOTIFY_DB", "/tmp/override-notifications.db")
	cfg, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.DBPath(); got != "/tmp/override-notifications.db" {
		t.Errorf("DBPath() override = %q", got)
	}
}

func TestDirHonoursHomeEnv(t *testing.T) {
	clearNotifyEnv(t)

	custom := filepath.Join(t.TempDir(), "custom-home")
	t.Setenv("TELEGRAM_NOTIFY_HOME", custom)

	got, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if got != custom {
		t.Errorf("Dir() = %q, want %q", got, custom)
	}
}

func TestDirExpandsTilde(t *testing.T) {
	clearNotifyEnv(t)

	t.Setenv("TELEGRAM_NOTIFY_HOME", "~/some-notify-dir")
	got, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if want := filepath.Join(home, "some-notify-dir"); got != want {
		t.Errorf("Dir() = %q, want %q", got, want)
	}
}

func TestRedactToken(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"123456:ABC":  "123456:***",
		"no-colon":    "***",
		"123456:A:B":  "123456:***",
		":":           ":***",
		" 123456:ABC": " 123456:***",
	}
	for in, want := range cases {
		if got := RedactToken(in); got != want {
			t.Errorf("RedactToken(%q) = %q, want %q", in, got, want)
		}
	}
}
