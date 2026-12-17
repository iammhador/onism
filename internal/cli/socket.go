//go:build !js

package cli

import (
	"net/http"

	"github.com/coder/websocket"
)

// acceptSocket turns a request into a WebSocket. The default options reject
// a page from another origin.
func acceptSocket(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	return websocket.Accept(w, r, nil)
}
