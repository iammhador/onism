package cli

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"vault/internal/blob"
	"vault/internal/config"
	"vault/internal/entry"
	"vault/internal/keys"
	"vault/internal/remote"
	"vault/internal/store"
)

// Managing places from Settings: POST /api/place.
//
//	{"action":"delete", "where":"studio"}          workspace: its key is destroyed everywhere
//	{"action":"delete", "where":"agency/webshop"}     project: its items are deleted
//	{"action":"rename", "where":"agency/webshop", "name":"shop"}
//	{"action":"rename", "where":"studio", "name":"cc"}   workspace: re-keyed under the new name
//	{"action":"new_workspace", "name":"family"}
//
// "where" may also be an alias (mobileapp). Aliases pointing at a deleted or
// renamed place are updated, and so is the default place.
type placeReq struct {
	Action string `json:"action"`
	Where  string `json:"where"`
	Name   string `json:"name"`
}

func (a *App) apiPlace(r *http.Request) (any, int, error) {
	var b placeReq
	if err := decode(r, &b); err != nil {
		return nil, 0, err
	}
	b.Name = strings.TrimPrefix(strings.TrimSpace(b.Name), "@")
	if b.Action == "new_workspace" {
		if err := a.newWorkspace(b.Name); err != nil {
			return nil, 0, err
		}
		return a.placeDone("Added @" + b.Name)
	}
	wss, _, err := a.workspaces(false)
	if err != nil {
		return nil, 0, err
	}
	// Exact only: "ws" is a workspace and "ws/project" a project. No alias or
	// project-name fallback, so a stale or repeated request can never land on
	// a different place that happens to share a name.
	raw := strings.TrimPrefix(strings.TrimSpace(b.Where), "@")
	wsName, project, isProject := strings.Cut(raw, "/")
	w := findWS(wss, wsName)
	if raw == "" || w == nil || (isProject && !placeRe.MatchString(raw)) {
		return nil, 0, badReq("no such place: @" + raw + " (it may have been renamed or deleted already)")
	}
	switch b.Action {
	case "color":
		if b.Name != "" && !placeColors[b.Name] {
			return nil, 0, badReq("unknown colour")
		}
		if err := config.SetColor(raw, b.Name); err != nil {
			return nil, 0, err
		}
		return a.placeDone("Colour saved")
	case "delete":
		if isProject {
			n, err := a.deleteProject(*w, project)
			if err != nil {
				return nil, 0, err
			}
			return a.placeDone(fmt.Sprintf("Deleted @%s · %d item%s", project, n, plural(n)))
		}
		if len(wss) < 2 {
			return nil, 0, badReq("this is your only workspace; add another one before deleting it")
		}
		n, err := a.deleteWorkspace(*w, wss)
		if err != nil {
			return nil, 0, err
		}
		return a.placeDone(fmt.Sprintf("Deleted @%s · %d item%s", w.Name, n, plural(n)))
	case "rename":
		if isProject {
			if !placeRe.MatchString(b.Name) || strings.Contains(b.Name, "/") {
				return nil, 0, badReq("a project name is letters, digits, - and _ (e.g. webshop)")
			}
			n, err := a.renameProject(*w, project, b.Name)
			if err != nil {
				return nil, 0, err
			}
			return a.placeDone(fmt.Sprintf("Renamed to @%s · %d item%s", b.Name, n, plural(n)))
		}
		if err := a.renameWorkspace(*w, wss, b.Name); err != nil {
			return nil, 0, err
		}
		return a.placeDone("Renamed to @" + b.Name)
	}
	return nil, 0, badReq("unknown action")
}

// placeColors are the colour names the web app knows (style.css --pc-*).
var placeColors = map[string]bool{"red": true, "orange": true, "amber": true, "lime": true, "green": true, "teal": true, "blue": true, "violet": true, "pink": true, "gray": true}

func (a *App) placeDone(msg string) (any, int, error) {
	if cfg, err := config.Load(); err == nil {
		a.Cfg = cfg
	}
	a.pushInBackground()
	ps, err := a.places()
	if err != nil {
		return nil, 0, err
	}
	return map[string]any{"message": msg, "state": a.apiState(), "places": map[string]any{"places": ps, "default": a.Cfg.Default, "archived": a.archivedPlaces()}}, 200, nil
}

// inPlace lists every item (archived too) in the workspace, or in one of
// its projects when project is set.
func (a *App) inPlace(w keys.Workspace, project string) ([]*store.View, error) {
	vs, err := a.liveViews()
	if err != nil {
		return nil, err
	}
	var out []*store.View
	for _, v := range vs {
		if v.WS.IDHex() != w.IDHex() {
			continue
		}
		if project == "" || v.Project == project {
			out = append(out, v)
		}
	}
	return out, nil
}

func (a *App) deleteProject(w keys.Workspace, project string) (int, error) {
	vs, err := a.inPlace(w, project)
	if err != nil {
		return 0, err
	}
	for _, v := range vs {
		if _, err := a.st.Append(*v.WS, &entry.Payload{Op: entry.OpDel, ItemID: v.ID, Prev: v.AllHeadIDs(), TS: a.now().UnixMilli()}); err != nil {
			return 0, err
		}
	}
	return len(vs), a.retarget(w.Name+"/"+project, "", w.Name)
}

func (a *App) renameProject(w keys.Workspace, project, name string) (int, error) {
	if name == project {
		return 0, badReq("that is already its name")
	}
	all, err := a.inPlace(w, "")
	if err != nil {
		return 0, err
	}
	for _, v := range all {
		// Only a change of case may "collide" with itself.
		if v.Project != project && strings.EqualFold(v.Project, name) {
			return 0, badReq("@" + w.Name + "/" + v.Project + " already exists; pick another name")
		}
	}
	vs, err := a.inPlace(w, project)
	if err != nil {
		return 0, err
	}
	conflicts := 0
	for _, v := range vs {
		if v.Conflict || len(v.Heads) > 1 {
			conflicts++
		}
	}
	if conflicts > 0 {
		if conflicts == 1 {
			return 0, badReq("1 item here was edited on two devices at once: open it and save it first, then rename")
		}
		return 0, badReq(fmt.Sprintf("%d items here were edited on two devices at once: open and save them first, then rename", conflicts))
	}
	for _, v := range vs {
		it := v.Item
		it.Project = name
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return 0, err
		}
	}
	return len(vs), a.retarget(w.Name+"/"+project, w.Name+"/"+name, w.Name)
}

// deleteWorkspace destroys the workspace key here, in the bucket and on each
// other device (a retirement with no replacement), so its items can't be
// read anywhere any more.
func (a *App) deleteWorkspace(w keys.Workspace, wss []keys.Workspace) (int, error) {
	gmk, err := a.gmk(w.Group, false)
	if err != nil {
		return 0, err
	}
	a.syncFirst()
	vs, err := a.inPlace(w, "")
	if err != nil {
		return 0, err
	}
	r := &keys.Retirement{Frontier: map[string]uint64{}, Map: map[string]string{}, TS: a.now().UnixMilli()}
	if err := keys.WriteRetirement(a.Home, w.Group, gmk, w.IDHex(), r); err != nil {
		return 0, err
	}
	next := ""
	for _, o := range wss {
		if o.IDHex() != w.IDHex() {
			next = o.Name
			break
		}
	}
	if err := a.retarget(w.Name, "", next); err != nil {
		return 0, err
	}
	return len(vs), keys.DropKey(a.Home, w.Group, w.IDHex())
}

// renameWorkspace copies the workspace's items under a new key with the new
// name (the same as `onism rekey`), so the old name disappears everywhere.
func (a *App) renameWorkspace(w keys.Workspace, wss []keys.Workspace, name string) error {
	if !keys.ValidName(name) {
		return badReq("a workspace name is lowercase letters, digits and - (e.g. family)")
	}
	if findWS(wss, name) != nil {
		return badReq("@" + name + " already exists")
	}
	gmk, err := a.gmk(w.Group, false)
	if err != nil {
		return err
	}
	a.syncFirst()
	neu, err := keys.CreateWorkspace(a.Home, w.Group, gmk, name)
	if err != nil {
		return err
	}
	r, _, err := a.st.Rekey(w, *neu)
	if err == nil {
		_, err = blob.Rekey(a.Home, w, *neu) // attachments follow under the new key
	}
	if err != nil {
		_ = keys.DropKey(a.Home, w.Group, neu.IDHex())
		return fmt.Errorf("rename: %w", err)
	}
	if err := keys.WriteRetirement(a.Home, w.Group, gmk, w.IDHex(), r); err != nil {
		return err
	}
	if err := a.retarget(w.Name, name, name); err != nil {
		return err
	}
	return keys.DropKey(a.Home, w.Group, w.IDHex())
}

func (a *App) newWorkspace(name string) error {
	if !keys.ValidName(name) {
		return badReq("a workspace name is lowercase letters, digits and - (e.g. family)")
	}
	wss, _, err := a.workspaces(false)
	if err != nil {
		return err
	}
	if findWS(wss, name) != nil {
		return badReq("@" + name + " already exists")
	}
	group := a.defaultGroup()
	gmk, err := a.gmk(group, false)
	if err != nil {
		return err
	}
	_, err = keys.CreateWorkspace(a.Home, group, gmk, name)
	return err
}

// syncFirst pulls what the other devices pushed before a workspace is
// re-keyed or deleted, so as little as possible arrives late.
func (a *App) syncFirst() {
	if a.remoteConfigured() {
		_, _ = a.doSync(remote.Both, true, time.Minute)
	}
}

// retarget fixes aliases and the default after the place old (a workspace
// or "ws/project") was renamed to neu, or deleted (neu == ""). fallback is
// the new default when the default pointed into a deleted place.
func (a *App) retarget(old, neu, fallback string) error {
	// Start from the file as it is now (it may have been edited by hand
	// while the server was running).
	if cfg, err := config.Load(); err == nil {
		a.Cfg = cfg
	}
	_, oldProject, oldIsProject := strings.Cut(old, "/")
	moved := func(t string) (string, bool) {
		if t == old {
			return neu, true
		}
		// "webshop" (a bare project name) meant "agency/webshop".
		if oldIsProject && t == oldProject && a.Cfg.Alias[t] == "" {
			if neu == "" {
				return "", true
			}
			_, np, _ := strings.Cut(neu, "/")
			return np, true
		}
		if !strings.Contains(old, "/") && strings.HasPrefix(t, old+"/") {
			if neu == "" {
				return "", true
			}
			return neu + strings.TrimPrefix(t, old), true
		}
		return t, false
	}
	names := make([]string, 0, len(a.Cfg.Alias))
	for n := range a.Cfg.Alias {
		names = append(names, n)
	}
	sort.Strings(names)
	defGone, newDef := false, ""
	for _, n := range names {
		t, ok := moved(a.Cfg.Alias[n])
		if !ok {
			continue
		}
		if oldIsProject && n == oldProject {
			// An alias named after the project itself (mobileapp =
			// "agency/mobileapp"): the project's own new name takes over.
			if err := config.SetAlias(n, ""); err != nil {
				return err
			}
			if a.Cfg.Default == n {
				if t == "" {
					defGone = true
				} else {
					newDef = t
				}
			}
			continue
		}
		if err := config.SetAlias(n, t); err != nil {
			return err
		}
		if t == "" && strings.EqualFold(a.Cfg.Default, n) {
			defGone = true
		}
	}
	if d, ok := moved(a.Cfg.Default); ok && !defGone {
		if d == "" {
			defGone = true
		} else if err := config.SetDefault(d); err != nil {
			return err
		}
	}
	for place, c := range a.Cfg.Colors {
		if t, ok := moved(place); ok {
			if err := config.SetColor(place, ""); err != nil {
				return err
			}
			if t != "" && strings.Contains(t, "/") == strings.Contains(place, "/") {
				if err := config.SetColor(t, c); err != nil {
					return err
				}
			}
		}
	}
	if newDef != "" {
		if err := config.SetDefault(newDef); err != nil {
			return err
		}
	}
	if defGone && fallback != "" {
		if err := config.SetDefault(fallback); err != nil {
			return err
		}
	}
	if cfg, err := config.Load(); err == nil {
		a.Cfg = cfg
	}
	return nil
}
