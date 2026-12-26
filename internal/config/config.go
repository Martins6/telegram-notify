// Package config loads telegram-notify configuration.
//
// Precedence (highest first):
//  1. Shell environment variables exported in the current process
//  2. The config file at ~/.telegram-notify/config.toml ("global env")
//
// Environment variables:
//
//	TELEGRAM_NOTIFY_HOME             override the config directory (default ~/.telegram-notify)
//	TELEGRAM_NOTIFY_DEFAULT_ACCOUNT  name of the default account
//	TELEGRAM_NOTIFY_<ACCOUNT>_TOKEN  bot token for <account>
//	TELEGRAM_NOTIFY_<ACCOUNT>_CHAT_ID target chat id for <account>
//	TELEGRAM_NOTIFY_DB               override the sqlite database path
//
// <ACCOUNT> is the account name uppercased with every non-alphanumeric
// character replaced by "_" (e.g. "work-alerts" -> TELEGRAM_NOTIFY_WORK_ALERTS_TOKEN).
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	// DirName is the name of the config directory under the user's home.
	DirName = ".telegram-notify"
	// ConfigFileName is the name of the TOML config file inside DirName.
	ConfigFileName = "config.toml"
	// DBFileName is the name of the sqlite database inside DirName.
	DBFileName = "notifications.db"

	// EnvPrefix is the common prefix of every environment variable.
	EnvPrefix = "TELEGRAM_NOTIFY_"
	// EnvHome overrides the config directory.
	EnvHome = EnvPrefix + "HOME"
	// EnvDefaultAccount overrides the default account name.
	EnvDefaultAccount = EnvPrefix + "DEFAULT_ACCOUNT"
	// EnvDB overrides the sqlite database path.
	EnvDB = EnvPrefix + "DB"

	tokenSuffix  = "_TOKEN"
	chatIDSuffix = "_CHAT_ID"
)

// Account is a resolved Telegram destination.
type Account struct {
	Name   string
	Token  string
	ChatID string
	// Source records where the values came from: "toml", "env" or "toml+env".
	Source string
}

// Config is the merged view of config.toml and the environment.
type Config struct {
	// Dir is the config directory (e.g. ~/.telegram-notify).
	Dir string
	// Path is the config file path (e.g. ~/.telegram-notify/config.toml).
	Path string
	// DefaultAccount is the resolved default account name.
	DefaultAccount string
	// Accounts maps account name -> account.
	Accounts map[string]Account
	// DBOverride is the value of TELEGRAM_NOTIFY_DB (empty when unset).
	DBOverride string
}

type fileConfig struct {
	DefaultAccount string                 `toml:"default_account"`
	Accounts       map[string]fileAccount `toml:"accounts"`
}

type fileAccount struct {
	Token  string `toml:"token"`
	ChatID any    `toml:"chat_id"`
}

// Dir returns the config directory: $TELEGRAM_NOTIFY_HOME if set, otherwise
// $HOME/.telegram-notify.
func Dir() (string, error) {
	if v := strings.TrimSpace(os.Getenv(EnvHome)); v != "" {
		return expandHome(v)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, DirName), nil
}

func expandHome(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/")), nil
	}
	return p, nil
}

// LoadDefault is Load with the directory resolved from the environment.
func LoadDefault() (*Config, error) { return Load("") }

// Load reads <dir>/config.toml (missing file is fine) and merges environment
// overrides on top. When dir is empty the directory is resolved via Dir().
func Load(dir string) (*Config, error) {
	if dir == "" {
		d, err := Dir()
		if err != nil {
			return nil, err
		}
		dir = d
	}

	cfg := &Config{
		Dir:      dir,
		Path:     filepath.Join(dir, ConfigFileName),
		Accounts: map[string]Account{},
	}

	if err := cfg.loadFile(); err != nil {
		return nil, err
	}
	cfg.applyEnv()

	if cfg.DefaultAccount == "" {
		cfg.DefaultAccount = "default"
	}
	return cfg, nil
}

func (c *Config) loadFile() error {
	data, err := os.ReadFile(c.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read %s: %w", c.Path, err)
	}

	var fc fileConfig
	md, err := toml.Decode(string(data), &fc)
	if err != nil {
		return fmt.Errorf("parse %s: %w", c.Path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, 0, len(undecoded))
		for _, k := range undecoded {
			keys = append(keys, k.String())
		}
		return fmt.Errorf("parse %s: unknown key(s): %s", c.Path, strings.Join(keys, ", "))
	}

	c.DefaultAccount = fc.DefaultAccount
	for name, a := range fc.Accounts {
		chatID, err := chatIDString(a.ChatID)
		if err != nil {
			return fmt.Errorf("%s: accounts.%s.chat_id: %w", c.Path, name, err)
		}
		c.Accounts[name] = Account{Name: name, Token: a.Token, ChatID: chatID, Source: "toml"}
	}
	return nil
}

func chatIDString(v any) (string, error) {
	switch t := v.(type) {
	case nil:
		return "", nil
	case string:
		return strings.TrimSpace(t), nil
	case int64:
		return strconv.FormatInt(t, 10), nil
	case int:
		return strconv.Itoa(t), nil
	default:
		return "", fmt.Errorf("must be a string or integer, got %T", v)
	}
}

// envKey normalizes an account name to the infix used in env var names.
func envKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

func (c *Config) applyEnv() {
	// Map env infix -> existing toml account name so overrides land on the
	// same account even when the TOML name has dashes/spaces.
	byKey := map[string]string{}
	for name := range c.Accounts {
		byKey[envKey(name)] = name
	}

	if v := strings.TrimSpace(os.Getenv(EnvDefaultAccount)); v != "" {
		c.DefaultAccount = v
	}
	c.DBOverride = strings.TrimSpace(os.Getenv(EnvDB))

	for _, kv := range os.Environ() {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(name, EnvPrefix) {
			continue
		}
		rest := strings.TrimPrefix(name, EnvPrefix)
		if rest == "HOME" || rest == "DEFAULT_ACCOUNT" || rest == "DB" {
			continue
		}

		var key, field string
		switch {
		case strings.HasSuffix(rest, tokenSuffix):
			key, field = strings.TrimSuffix(rest, tokenSuffix), "token"
		case strings.HasSuffix(rest, chatIDSuffix):
			key, field = strings.TrimSuffix(rest, chatIDSuffix), "chat_id"
		default:
			continue
		}
		if key == "" || strings.TrimSpace(value) == "" {
			// An empty variable is treated as unset so it never wipes a
			// value configured in the TOML file.
			continue
		}

		accountName, ok := byKey[key]
		if !ok {
			accountName = strings.ToLower(key)
		}
		acc, exists := c.Accounts[accountName]
		if !exists {
			acc = Account{Name: accountName, Source: "env"}
		} else if acc.Source == "toml" {
			acc.Source = "toml+env"
		}
		switch field {
		case "token":
			acc.Token = strings.TrimSpace(value)
		case "chat_id":
			acc.ChatID = strings.TrimSpace(value)
		}
		acc.Name = accountName
		c.Accounts[accountName] = acc
	}
}

// List returns all accounts sorted by name.
func (c *Config) List() []Account {
	out := make([]Account, 0, len(c.Accounts))
	for _, a := range c.Accounts {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Resolve returns the account to use. An empty name selects the default
// account. It errors when the account is unknown or incomplete.
func (c *Config) Resolve(name string) (Account, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = c.DefaultAccount
	}
	acc, ok := c.Accounts[name]
	if !ok {
		return Account{}, fmt.Errorf("unknown account %q (configured: %s)", name, c.accountNames())
	}
	if acc.Token == "" {
		return Account{}, fmt.Errorf("account %q has no token: set accounts.%s.token in %s or %s%s%s",
			name, name, c.Path, EnvPrefix, envKey(name), tokenSuffix)
	}
	if acc.ChatID == "" {
		return Account{}, fmt.Errorf("account %q has no chat_id: set accounts.%s.chat_id in %s or %s%s%s",
			name, name, c.Path, EnvPrefix, envKey(name), chatIDSuffix)
	}
	return acc, nil
}

func (c *Config) accountNames() string {
	if len(c.Accounts) == 0 {
		return "none"
	}
	names := make([]string, 0, len(c.Accounts))
	for n := range c.Accounts {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// DBPath returns the sqlite database path: TELEGRAM_NOTIFY_DB if set,
// otherwise <Dir>/notifications.db.
func (c *Config) DBPath() string {
	if c.DBOverride != "" {
		if p, err := expandHome(c.DBOverride); err == nil {
			return p
		}
		return c.DBOverride
	}
	return filepath.Join(c.Dir, DBFileName)
}

// RedactToken masks a bot token for display: "123456:AB...xyz" -> "123456:***".
func RedactToken(token string) string {
	if token == "" {
		return ""
	}
	id, _, hasColon := strings.Cut(token, ":")
	if !hasColon {
		return "***"
	}
	return id + ":***"
}
