package cli

import (
	"net/http"
	"strings"
)

// apiXMore routes the other /api/x/ endpoints (keys, files, snippets,
// monitoring, Claude). handled=false: no such endpoint.
func (a *App) apiXMore(w http.ResponseWriter, r *http.Request, path string, post bool) (any, error, bool) {
	switch {
	case path == "sshkey/install" && post:
		res, err := a.xKeyInstall(r)
		return res, err, true
	case path == "update/status" && !post:
		res, err := a.xUpdateStatus(r)
		return res, err, true
	case path == "update/setting" && post:
		res, err := a.xUpdateSetting(r)
		return res, err, true
	case path == "update/run" && post:
		res, err := a.xUpdateRun(r)
		return res, err, true
	case path == "power/check" && post:
		res, err := a.xPowerCheck(r)
		return res, err, true
	case path == "power/off" && post:
		res, err := a.xPowerOff(r)
		return res, err, true
	case path == "power/cancel" && post:
		res, err := a.xPowerCancel(r)
		return res, err, true
	case path == "power/setup" && post:
		res, err := a.xPowerSetup(r)
		return res, err, true
	case path == "monitor/run" && post:
		res, err := a.xMonitorRun(r)
		return res, err, true
	case path == "domain/expiry" && post:
		res, err := a.xDomainExpiry(r)
		return res, err, true
	case path == "monitor/live" && post:
		res, err := a.xMonitorLive(r)
		return res, err, true
	case path == "server/processes" && post:
		res, err := a.xProcesses(r)
		return res, err, true
	case path == "server/kill" && post:
		res, err := a.xKill(r)
		return res, err, true
	case path == "monitor/enable" && post:
		res, err := a.xMonitorEnable(r)
		return res, err, true
	case path == "snippet/run" && post:
		res, err := a.xSnippetRun(r)
		return res, err, true
	case (path == "server/docker" || path == "server/services" || path == "server/security") && post:
		res, err := a.xServerInfo(r, strings.TrimPrefix(path, "server/"))
		return res, err, true
	case path == "server/docker-action" && post:
		res, err := a.xDockerAction(r)
		return res, err, true
	case strings.HasPrefix(path, "files/"):
		op := strings.TrimPrefix(path, "files/")
		getOps := map[string]bool{"ls": true, "get": true, "read": true}
		if getOps[op] == post && op != "put" {
			return nil, &apiErr{405, "bad_request", "method not allowed", nil}, true
		}
		res, err := a.xFiles(w, r, op)
		return res, err, true
	case path == "web/open" && post:
		res, err := a.xWebOpen(r)
		return res, err, true
	case path == "vnc/open" && post:
		res, err := a.xVNCOpen(r)
		return res, err, true
	case path == "vnc/output" && post:
		res, err := a.xVNCOutput(r)
		return res, err, true
	case path == "vnc/sound" && post:
		res, err := a.xVNCSound(r)
		return res, err, true
	case path == "fwd/start" && post:
		res, err := a.xFwdStart(r)
		return res, err, true
	case path == "fwd/stop" && post:
		var b struct {
			ID string `json:"id"`
		}
		if err := decode(r, &b); err != nil {
			return nil, err, true
		}
		a.ssh.fwds.Stop(b.ID)
		return map[string]any{"forwards": a.ssh.fwds.List()}, nil, true
	case path == "claude/setup" && post:
		res, err := a.xClaudeSetup(r)
		return res, err, true
	case path == "term/leave-scroll" && post:
		res, err := a.xTermLeaveScroll(r)
		return res, err, true
	case path == "claude/send" && post:
		res, err := a.xClaudeSend(r)
		return res, err, true
	case path == "claude/start" && post:
		res, err := a.xClaudeStart(r)
		return res, err, true
	case path == "claude/continue" && post:
		res, err := a.xClaudeContinue(r)
		return res, err, true
	case path == "claude/repos" && post:
		res, err := a.xClaudeRepos(r)
		return res, err, true
	case path == "claude/diff" && post:
		res, err := a.xClaudeDiff(r)
		return res, err, true
	case path == "claude/git" && post:
		res, err := a.xClaudeGit(r)
		return res, err, true
	case path == "claude/usage" && post:
		res, err := a.xClaudeUsage(r)
		return res, err, true
	}
	return nil, nil, false
}
