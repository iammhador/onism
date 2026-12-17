package cli

import (
	"fmt"
	"net/http"
	"strconv"
)

// rawResp is an API answer that isn't JSON: a calendar, a file, a backup.
type rawResp struct {
	data     []byte
	ctype    string
	filename string // set: sent as a download
}

func (r *rawResp) write(w http.ResponseWriter) {
	w.Header().Set("Content-Type", r.ctype)
	// Files from the vault are data, never a page that runs.
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'")
	w.Header().Set("Content-Length", strconv.Itoa(len(r.data)))
	if r.filename != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", r.filename))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(r.data)
}

// apiExtra: password health and the calendar.
func (a *App) apiExtra(r *http.Request, path string, post bool) (any, int, error, bool) {
	if res, code, err, ok := a.apiRenewals(r, path, post); ok {
		return res, code, err, true
	}
	switch {
	case path == "health" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		return a.passwordHealth(vs), 200, nil, true

	case path == "health/breach" && post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		res, err := a.leakCheck(vs)
		if err != nil {
			// Offline or the service is busy: say so plainly, not as a 500.
			return map[string]any{"error": err.Error()}, 200, nil, true
		}
		return res, 200, nil, true

	case path == "calendar" && !post:
		tok, err := a.serveToken()
		if err != nil {
			return nil, 0, err, true
		}
		// r.Host is 127.0.0.1:<port> or localhost:<port> (checked by the handler).
		return map[string]any{"url": "http://" + r.Host + "/calendar/" + calendarToken(tok) + ".ics"}, 200, nil, true

	case path == "calendar.ics" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		return &rawResp{data: a.buildICS(vs), ctype: "text/calendar; charset=utf-8", filename: "onism.ics"}, 200, nil, true
	}
	return nil, 0, nil, false
}
