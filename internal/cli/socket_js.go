package cli

import (
	"net/http"

	"github.com/coder/websocket"
)

// acceptSocket in the browser demo: the page made a pair of sockets and kept
// one end. This opens the other one (see demo/demo.js).
func acceptSocket(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	c, _, err := websocket.Dial(r.Context(), "ws://demo.invalid/"+r.Header.Get("X-Demo-Socket"), nil)
	return c, err
}
