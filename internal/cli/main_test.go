package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// The tests never read or write the settings of whoever runs them.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "onism-cli-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("VAULT_CONFIG", filepath.Join(dir, "config.toml"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
