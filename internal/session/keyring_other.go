//go:build (!linux || android) && !js

package session

// Android's app seccomp policy kills processes that call keyctl, so the
// keyring backend is compiled out there and the agent is used instead.
const (
	defaultBackend   = "agent"
	keyringSupported = false
)

func newKeyring(ns string) backend { return newAgent(ns) }
