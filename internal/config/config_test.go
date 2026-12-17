package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetAlias(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("VAULT_CONFIG", p)
	if _, _, err := WriteDefault(); err != nil {
		t.Fatal(err)
	}
	steps := []struct{ name, target string }{
		{"acme", ""},                  // remove
		{"mobileapp", "agency/mk"},    // change
		{"webshop", "agency/webshop"}, // add
		{"odd name", "agency/x"},      // needs quoting
	}
	for _, s := range steps {
		if err := SetAlias(s.name, s.target); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"mobileapp": "agency/mk", "webshop": "agency/webshop", "odd name": "agency/x"}
	if len(c.Alias) != len(want) {
		t.Fatalf("aliases %v", c.Alias)
	}
	for k, v := range want {
		if c.Alias[k] != v {
			t.Fatalf("alias %s = %q, want %q (all: %v)", k, c.Alias[k], v, c.Alias)
		}
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "# vault config") || c.Default != "personal" {
		t.Fatalf("rest of the file was not kept:\n%s", b)
	}
	// A file without an [alias] table gets one.
	if err := os.WriteFile(p, []byte("default = \"x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetAlias("a", "w/p"); err != nil {
		t.Fatal(err)
	}
	if c, _ = Load(); c.Alias["a"] != "w/p" || c.Default != "x" {
		t.Fatalf("got %+v", c)
	}
}

func TestSetAliasOddFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("VAULT_CONFIG", p)
	for _, start := range []string{
		"default = \"x\"\n[alias]   # my shortcuts\nms = \"a/b\"\n",
		"default = \"x\"\n[ alias ]\n'ms' = \"a/b\"\n",
		"default = \"x\"\r\n[alias]\r\nms = \"a/b\"\r\n[other]\r\nk = 1\r\n",
	} {
		if err := os.WriteFile(p, []byte(start), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := SetAlias("ms", "a/c"); err != nil {
			t.Fatalf("%q: %v", start, err)
		}
		c, err := Load()
		if err != nil || c.Alias["ms"] != "a/c" || len(c.Alias) != 1 {
			t.Fatalf("%q: got %+v, %v", start, c, err)
		}
		if err := SetAlias("ms", ""); err != nil {
			t.Fatalf("%q remove: %v", start, err)
		}
		if c, err = Load(); err != nil || len(c.Alias) != 0 {
			t.Fatalf("%q remove: got %+v, %v", start, c, err)
		}
	}
	// Dotted keys: either refuse and leave the file alone, or produce a file
	// that still parses with both aliases.
	orig := "alias.ms = \"a/b\"\n"
	_ = os.WriteFile(p, []byte(orig), 0o600)
	if err := SetAlias("x", "a/c"); err != nil {
		if b, _ := os.ReadFile(p); string(b) != orig {
			t.Fatalf("refused but changed the file: %q", b)
		}
	} else if c, err := Load(); err != nil || c.Alias["ms"] != "a/b" || c.Alias["x"] != "a/c" {
		t.Fatalf("dotted keys: got %+v, %v", c, err)
	}
}

func TestSetCheckUpdates(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("VAULT_CONFIG", p)
	on := func() bool {
		t.Helper()
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		return c.CheckUpdates
	}
	if !on() {
		t.Fatal("off without a file")
	}
	if err := os.WriteFile(p, []byte("# mine\ndefault = \"acme\"\n\n[alias]\nms = \"work/mysite\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{false, true, false} {
		if err := SetCheckUpdates(want); err != nil || on() != want {
			t.Fatalf("set %v: %v", want, err)
		}
	}
	b, _ := os.ReadFile(p)
	if s := string(b); strings.Count(s, "check_updates") != 1 || !strings.Contains(s, "# mine") || !strings.Contains(s, "ms = ") {
		t.Fatalf("%s", s)
	}
	// A line it can't change safely: the file stays as it is.
	if err := os.WriteFile(p, []byte("  check_updates = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if SetCheckUpdates(false) == nil || !on() {
		t.Fatal("wrote a file that doesn't parse")
	}
}
