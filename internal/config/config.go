// Package config reads ~/.config/vault/config.toml. It holds per-device
// preferences and @aliases only, never secrets, so it can live in dotfiles.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"vault/internal/fsutil"
)

type Config struct {
	// Default is the @target used when a capture line has none. Set it per
	// device: "mobileapp" at the office, "acme" at home.
	Default     string `toml:"default"`
	Editor      string `toml:"editor"`
	ClipSeconds int    `toml:"clip_clear_seconds"`
	LockMinutes int    `toml:"lock_minutes"`
	// RemindBefore sends a heads-up this many minutes before a reminder.
	RemindBefore int `toml:"remind_before_minutes"`
	ServePort    int `toml:"serve_port"`
	// ServeHosts are extra addresses (host:port, as the browser sends it)
	// the web app answers on, for a proxy such as `tailscale serve`
	// (docs/GUIDE.md). The app itself still listens on 127.0.0.1 only.
	ServeHosts []string `toml:"serve_hosts"`
	// CheckUpdates lets ONISM ask GitHub for a newer version (on unless the
	// file says false). Set in Settings → App.
	CheckUpdates bool              `toml:"check_updates"`
	Alias        map[string]string `toml:"alias"`
	// Colors gives a place ("agency" or "agency/webshop") a colour name
	// other than the one picked from its name. Set in Settings → Places.
	Colors map[string]string `toml:"colors"`
	Path   string            `toml:"-"`
}

// Home is the data directory: $VAULT_HOME, else $XDG_DATA_HOME/vault, else
// ~/.local/share/vault.
func Home() string {
	if h := os.Getenv("VAULT_HOME"); h != "" {
		return h
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "vault")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "share", "vault")
}

// Path is $VAULT_CONFIG, else $XDG_CONFIG_HOME/vault/config.toml, else
// ~/.config/vault/config.toml.
func Path() string {
	if p := os.Getenv("VAULT_CONFIG"); p != "" {
		return p
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "vault", "config.toml")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "vault", "config.toml")
}

// Load reads the config, filling defaults. A missing file is not an error.
func Load() (*Config, error) {
	c := &Config{Path: Path(), CheckUpdates: true}
	if _, err := toml.DecodeFile(c.Path, c); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if c.ClipSeconds <= 0 {
		c.ClipSeconds = 20
	}
	if c.LockMinutes <= 0 {
		c.LockMinutes = 15
	}
	if c.RemindBefore == 0 {
		c.RemindBefore = 10
	}
	if c.ServePort == 0 {
		c.ServePort = 8787
	}
	if c.Default == "" {
		c.Default = "personal"
	}
	if c.Alias == nil {
		c.Alias = map[string]string{}
	}
	if c.Colors == nil {
		c.Colors = map[string]string{}
	}
	return c, nil
}

// Resolve turns an @target (without the @) into workspace and project.
// Aliases are checked first; otherwise "ws/project" or "ws" is taken as is.
func (c *Config) Resolve(target string) (ws, project string) {
	if target == "" {
		target = c.Default
	}
	target = strings.TrimPrefix(target, "@")
	if a, ok := c.Alias[target]; ok {
		target = a
	}
	ws, project, _ = strings.Cut(target, "/")
	return ws, project
}

const template = `# vault config: per-device preferences and @aliases. No secrets here.

# @target used when a line has none. Each device has its own, so a computer
# at work can use "work" and one at home "personal".
default = "personal"

# editor = "nvim"          # falls back to $VISUAL, $EDITOR, nvim, vi
# clip_clear_seconds = 20
# lock_minutes = 15
# remind_before_minutes = 10   # -1 turns the heads-up off
# check_updates = true     # false: never ask GitHub for a newer version

[alias]
# Extra short names for places, e.g.:
# ms = "work/mysite"
`

var defaultLine = regexp.MustCompile(`(?m)^default\s*=.*$`)
var updatesLine = regexp.MustCompile(`(?m)^check_updates\s*=.*$`)

// SetDefault sets the per-device default @target in the config file,
// keeping the rest of the file (comments, aliases) as it is.
func SetDefault(target string) error {
	return setLine(defaultLine, "default = "+strconv.Quote(target), func(c *Config) bool { return c.Default == target })
}

// SetCheckUpdates turns the checks for a newer version on or off.
func SetCheckUpdates(on bool) error {
	return setLine(updatesLine, "check_updates = "+strconv.FormatBool(on), func(c *Config) bool { return c.CheckUpdates == on })
}

// setLine replaces a top-level line, or adds it at the top of the file.
func setLine(re *regexp.Regexp, line string, ok func(*Config) bool) error {
	p, _, err := WriteDefault()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var out []byte
	if re.Match(b) {
		out = re.ReplaceAllLiteral(b, []byte(line))
	} else {
		out = append([]byte(line+"\n"), b...)
	}
	// Never write a file that no longer parses: every command reads it.
	var check Config
	if _, err := toml.Decode(string(out), &check); err != nil || !ok(&check) {
		return fmt.Errorf("could not change %s automatically; put %q in it by hand", p, line)
	}
	return fsutil.WriteAtomic(p, out, 0o600)
}

// WriteDefault creates the config file with examples if it does not exist.
func WriteDefault() (string, bool, error) {
	p := Path()
	if _, err := os.Stat(p); err == nil {
		return p, false, nil
	}
	return p, true, fsutil.WriteAtomic(p, []byte(template), 0o600)
}

// SetAlias sets name = target in the [alias] table, or removes name when
// target is "". The rest of the file (comments, other keys) is kept.
func SetAlias(name, target string) error {
	return setTableKey("alias", name, target, func(c *Config) string { return c.Alias[name] })
}

// SetColor sets the colour of a place in the [colors] table ("" removes it).
func SetColor(place, color string) error {
	return setTableKey("colors", place, color, func(c *Config) string { return c.Colors[place] })
}

func setTableKey(table, name, target string, got func(*Config) string) error {
	p, _, err := WriteDefault()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	var out []string
	inAlias, done := false, false
	keyRe := regexp.MustCompile(`^\s*(` + regexp.QuoteMeta(name) + `|"` + regexp.QuoteMeta(name) + `"|'` + regexp.QuoteMeta(name) + `')\s*=`)
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			if inAlias && !done && target != "" {
				out = append(out, aliasLine(name, target))
				done = true
			}
			inAlias = tableName(t) == table
		}
		if inAlias && keyRe.MatchString(l) {
			if target != "" && !done {
				out = append(out, aliasLine(name, target))
				done = true
			}
			continue
		}
		out = append(out, l)
		if i == len(lines)-1 && inAlias && !done && target != "" {
			// [alias] is the last table: add the line before any trailing blank.
			for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
				out = out[:len(out)-1]
			}
			out = append(out, aliasLine(name, target), "")
			done = true
		}
	}
	if !done && target != "" {
		out = append(out, "", "["+table+"]", aliasLine(name, target), "")
	}
	res := []byte(strings.Join(out, "\n"))
	// Never write a file that no longer parses or lost the change: every
	// vault command reads it.
	var check Config
	if _, err := toml.Decode(string(res), &check); err != nil || got(&check) != target {
		return fmt.Errorf("could not update %q in [%s] of %s automatically; edit it by hand", name, table, p)
	}
	return fsutil.WriteAtomic(p, res, 0o600)
}

// tableName reads a TOML table header such as "[alias]", "[ alias ]" or
// "[alias]  # shortcuts"; it returns "" for anything else.
func tableName(line string) string {
	if i := strings.Index(line, "#"); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "[") || strings.HasPrefix(line, "[[") || !strings.HasSuffix(line, "]") {
		return ""
	}
	return strings.Trim(strings.TrimSpace(line[1:len(line)-1]), `"'`)
}

func aliasLine(name, target string) string {
	k := name
	if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(k) { // "agency/shop" needs quotes
		k = strconv.Quote(k)
	}
	return k + " = " + strconv.Quote(target)
}
