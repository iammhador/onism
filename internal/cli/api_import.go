package cli

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"vault/internal/blob"
	"vault/internal/entry"
	"vault/internal/keys"
	"vault/internal/store"
)

// Import (Settings → Import):
//
//	POST /api/import?kind=keep|bitwarden|text&where=<ws or ws/project>&name=<file name>
//	POST /api/import?kind=servers|sshlocal   (see import_servers.go)
//
// The body is the exported file: a Google Takeout zip (or one Keep .json),
// a Bitwarden *unencrypted* .json export, or .txt/.md files (alone or in a
// .zip; Samsung Notes and Apple Notes can export these). Items already
// here with the same type, title and text are skipped, so importing the
// same file twice adds nothing.

const maxImportBytes = 150 << 20

var slugRe = regexp.MustCompile(`[^\p{L}\p{M}\p{N}_-]+`)

func slug(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-"), "-")
	if len([]rune(s)) > 40 {
		s = string([]rune(s)[:40])
	}
	return s
}

type importer struct {
	a        *App
	w        keys.Workspace
	project  string // "" = the workspace itself (Bitwarden folders become projects)
	seen     map[[32]byte]bool
	added    int
	skipped  int
	files    int
	warnings []string
	wsNames  map[string]bool
	keys     int // SSH keys brought in with servers
}

// itemKey: what makes two items the same for an import. The fields count
// (secret ones too, hashed with the rest): three "Google" logins with no
// notes are three accounts, not one imported and two "already here".
func itemKey(it *entry.Item) [32]byte {
	fs := make([]string, 0, len(it.Fields))
	for _, f := range it.Fields {
		fs = append(fs, f.K+"\x01"+strings.TrimSpace(f.V))
	}
	sort.Strings(fs)
	return sha256.Sum256([]byte(it.Type + "\x00" + it.Project + "\x00" + strings.TrimSpace(it.Title) + "\x00" + strings.TrimSpace(it.Body) + "\x00" + strings.Join(fs, "\x02")))
}

// add stores one imported item, unless an identical one is already there.
func (im *importer) add(it entry.Item, files map[string][]byte, updated time.Time) error {
	if strings.TrimSpace(it.Title) == "" {
		first, rest, _ := strings.Cut(strings.TrimSpace(it.Body), "\n")
		it.Title, it.Body = strings.TrimSpace(first), strings.TrimSpace(rest)
	}
	if it.Title == "" {
		it.Title = "Untitled"
	}
	if r := []rune(it.Title); len(r) > 300 {
		it.Title = string(r[:290]) + "…"
	}
	if it.Project == "" {
		it.Project = im.project
	}
	// An entry over 16 MiB can't be synced or restored from a backup, and
	// escaping can double text: big text stays out, with a word why.
	if len(it.Body) > 4<<20 {
		im.warnings = append(im.warnings, fmt.Sprintf("%q left out: its text is %d MB, over the 4 MB a note can hold (attach the file to a note instead)", it.Title, len(it.Body)>>20))
		im.skipped++
		return nil
	}
	k := itemKey(&it)
	if im.seen[k] {
		im.skipped++
		return nil
	}
	im.seen[k] = true
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		data := files[n]
		if len(data) == 0 || len(data) > blob.MaxSize || len(it.Files) >= maxFilesPerItem {
			continue
		}
		id, err := blob.Write(im.a.Home, im.w, data)
		if err != nil {
			return err
		}
		it.Files = append(it.Files, entry.FileRef{ID: id, Name: cleanFileName(n), Mime: safeMime("", n), Size: int64(len(data))})
		im.files++
	}
	ts := im.a.now()
	if !updated.IsZero() && updated.Before(ts) {
		ts = updated // keep the original date, so lists stay in a sensible order
	}
	_, err := im.a.st.Append(im.w, &entry.Payload{Op: entry.OpPut, ItemID: store.NewItemID(), Item: &it, TS: ts.UnixMilli()})
	if err == nil {
		im.added++
	}
	return err
}

func (a *App) apiImport(r *http.Request, p string, post bool) (any, int, error, bool) {
	if p != "import" || !post {
		return nil, 0, nil, false
	}
	q := r.URL.Query()
	wss, locked, err := a.workspaces(false)
	if err != nil {
		return nil, 0, err, true
	}
	place := strings.TrimPrefix(q.Get("where"), "@")
	kind := q.Get("kind")
	if place == "" && (kind == "servers" || kind == "sshlocal") {
		place = a.Cfg.Default // servers go to the usual place unless one is picked
		if place == "" && len(wss) > 0 {
			place = wss[0].Name
		}
	}
	if place == "" || !placeRe.MatchString(place) {
		return nil, 0, badReq("pick where the imported items go"), true
	}
	w, project, err := a.target(place, wss, locked)
	if err != nil {
		return nil, 0, badReq("no such place: @" + place), true
	}
	data, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxImportBytes))
	if err != nil {
		return nil, 0, badReq("the file is too big (150 MB at most)"), true
	}
	im := &importer{a: a, w: *w, project: project, seen: map[[32]byte]bool{}, wsNames: map[string]bool{}}
	for _, x := range wss {
		im.wsNames[x.Name] = true
	}
	vs, err := a.liveViews()
	if err != nil {
		return nil, 0, err, true
	}
	for _, v := range vs {
		if v.WS.IDHex() == w.IDHex() {
			it := v.Item
			im.seen[itemKey(&it)] = true
		}
	}
	name := strings.ToLower(q.Get("name"))
	switch kind {
	case "servers":
		err = im.servers(data, nil, "")
	case "sshlocal":
		if appMode() {
			err = badReq("the phone has no SSH config file: pick or paste one instead")
			break
		}
		text, include, dir, lerr := localSSHConfig()
		if lerr != nil {
			err = lerr
			break
		}
		if q.Get("keys") != "1" {
			dir = ""
		}
		err = im.servers(text, include, dir)
	case "keep":
		err = im.keep(data, name)
	case "bitwarden":
		err = im.bitwarden(data)
	case "text":
		err = im.text(data, name)
	default:
		err = badReq("unknown import kind")
	}
	if err != nil {
		if _, ok := err.(*apiErr); ok {
			return nil, 0, err, true
		}
		return nil, 0, badReq(err.Error()), true
	}
	if im.added > 0 {
		a.pushInBackground()
	}
	if im.added > 0 && (kind == "servers" || kind == "sshlocal") {
		if vs, err := a.liveViews(); err == nil {
			a.refreshMonitor(vs)
		}
	}
	return map[string]any{"added": im.added, "skipped": im.skipped, "files": im.files, "keys": im.keys, "warnings": nonNil(im.warnings)}, 200, nil, true
}

// zipFiles reads a zip into memory: name → bytes (directories left out).
func zipFiles(data []byte) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	var total int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.UncompressedSize64 > blob.MaxSize*2 {
			continue
		}
		total += int64(f.UncompressedSize64)
		if total > 400<<20 {
			return nil, fmt.Errorf("the zip unpacks to more than 400 MB: export less at a time")
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(rc, blob.MaxSize*2))
		rc.Close()
		if err == nil {
			out[f.Name] = b
		}
	}
	return out, nil
}

// ---- Google Keep (Takeout) --------------------------------------------------

type keepNote struct {
	Title       string `json:"title"`
	TextContent string `json:"textContent"`
	ListContent []struct {
		Text      string `json:"text"`
		IsChecked bool   `json:"isChecked"`
	} `json:"listContent"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Annotations []struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	} `json:"annotations"`
	Attachments []struct {
		FilePath string `json:"filePath"`
	} `json:"attachments"`
	IsTrashed bool  `json:"isTrashed"`
	IsArchive bool  `json:"isArchived"`
	IsPinned  bool  `json:"isPinned"`
	Edited    int64 `json:"userEditedTimestampUsec"`
}

func (im *importer) keep(data []byte, name string) error {
	files := map[string][]byte{}
	if bytes.HasPrefix(data, []byte("PK")) {
		var err error
		if files, err = zipFiles(data); err != nil {
			return fmt.Errorf("can't read the zip: %v", err)
		}
	} else {
		files[name] = data
	}
	byBase := map[string][]byte{}
	for n, b := range files {
		byBase[path.Base(n)] = b
	}
	var names []string
	for n := range files {
		if strings.HasSuffix(strings.ToLower(n), ".json") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	found := 0
	for _, n := range names {
		var k keepNote
		if json.Unmarshal(files[n], &k) != nil || (k.TextContent == "" && k.ListContent == nil && k.Title == "" && k.Attachments == nil) {
			continue
		}
		found++
		if k.IsTrashed {
			continue
		}
		body := k.TextContent
		if len(k.ListContent) > 0 {
			var b strings.Builder
			for _, l := range k.ListContent {
				mark := " "
				if l.IsChecked {
					mark = "x"
				}
				fmt.Fprintf(&b, "- [%s] %s\n", mark, l.Text)
			}
			body = strings.TrimRight(b.String(), "\n")
		}
		var links []entry.Field
		for _, an := range k.Annotations {
			if an.URL != "" && len(links) == 0 {
				links = append(links, entry.Field{K: "url", V: an.URL})
			}
		}
		tags := []string{"keep"}
		for _, l := range k.Labels {
			tags = append(tags, l.Name)
		}
		it := entry.Item{Type: "note", Title: strings.TrimSpace(k.Title), Body: strings.TrimSpace(body), Tags: cleanTags(tags), Pinned: k.IsPinned, Archived: k.IsArchive, Fields: links}
		att := map[string][]byte{}
		for _, at := range k.Attachments {
			if b, ok := byBase[path.Base(at.FilePath)]; ok {
				att[path.Base(at.FilePath)] = b
			} else {
				im.warnings = append(im.warnings, "missing attachment "+path.Base(at.FilePath))
			}
		}
		var ed time.Time
		if k.Edited > 0 {
			ed = time.UnixMicro(k.Edited)
		}
		if err := im.add(it, att, ed); err != nil {
			return err
		}
	}
	if found == 0 {
		return fmt.Errorf("no Google Keep notes in this file: use the Takeout .zip (Keep only) or one note's .json")
	}
	return nil
}

// ---- Bitwarden (unencrypted JSON export) -------------------------------------

type bwExport struct {
	Encrypted bool `json:"encrypted"`
	Folders   []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"folders"`
	Items []struct {
		Type     int    `json:"type"`
		Name     string `json:"name"`
		Notes    string `json:"notes"`
		FolderID string `json:"folderId"`
		Favorite bool   `json:"favorite"`
		Login    *struct {
			Username string `json:"username"`
			Password string `json:"password"`
			TOTP     string `json:"totp"`
			URIs     []struct {
				URI string `json:"uri"`
			} `json:"uris"`
		} `json:"login"`
		Card *struct {
			Cardholder string `json:"cardholderName"`
			Brand      string `json:"brand"`
			Number     string `json:"number"`
			ExpMonth   string `json:"expMonth"`
			ExpYear    string `json:"expYear"`
			Code       string `json:"code"`
		} `json:"card"`
		Identity *struct {
			Title, FirstName, MiddleName, LastName, Company, Email, Phone string
			Address1, Address2, City, State, PostalCode, Country          string
			SSN                                                           string `json:"ssn"`
			Passport                                                      string `json:"passportNumber"`
			License                                                       string `json:"licenseNumber"`
			Username                                                      string `json:"username"`
		} `json:"identity"`
		SSHKey *struct {
			Private     string `json:"privateKey"`
			Public      string `json:"publicKey"`
			Fingerprint string `json:"keyFingerprint"`
		} `json:"sshKey"`
		Fields []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
			Type  int    `json:"type"` // 0 text, 1 hidden, 2 boolean, 3 linked
		} `json:"fields"`
	} `json:"items"`
}

var fieldKeyClean = regexp.MustCompile(`[^a-z0-9_-]+`)

func fieldKey(s string, used map[string]bool) string {
	k := strings.Trim(fieldKeyClean.ReplaceAllString(strings.ToLower(s), "_"), "_-")
	if k == "" || k[0] < 'a' || k[0] > 'z' {
		k = "f_" + k
	}
	if len(k) > 28 {
		k = k[:28]
	}
	base := k
	for i := 2; used[k]; i++ {
		k = fmt.Sprintf("%s_%d", base, i)
	}
	used[k] = true
	return k
}

func (im *importer) bitwarden(data []byte) error {
	var ex bwExport
	err := json.Unmarshal(data, &ex)
	if err == nil && ex.Encrypted {
		return fmt.Errorf("this export is encrypted: export again as \".json\" (not \"encrypted\"), import it, then delete the file")
	}
	if err != nil || ex.Items == nil {
		return fmt.Errorf("this isn't a Bitwarden JSON export (Bitwarden → Tools → Export vault → .json)")
	}
	folder := map[string]string{}
	for _, f := range ex.Folders {
		s := slug(f.Name)
		if im.wsNames[s] { // "@work" would mean the workspace, not this folder
			s += "-folder"
		}
		folder[f.ID] = s
	}
	for _, b := range ex.Items {
		used := map[string]bool{}
		it := entry.Item{Title: strings.TrimSpace(b.Name), Body: strings.TrimSpace(b.Notes), Pinned: b.Favorite, Tags: []string{"bitwarden"}}
		if im.project == "" {
			it.Project = folder[b.FolderID]
		}
		add := func(k, v string, secret bool) {
			if strings.TrimSpace(v) != "" {
				it.Fields = append(it.Fields, entry.Field{K: fieldKey(k, used), V: v, Secret: secret})
			}
		}
		switch {
		case b.Type == 1 && b.Login != nil:
			it.Type = "login"
			add("user", b.Login.Username, false)
			// Every address (url, url2 …), and Android apps (androidapp://pkg)
			// as the "app" field, so autofill matches them all.
			var apps []string
			n := 0
			for _, u := range b.Login.URIs {
				v := strings.TrimSpace(u.URI)
				switch {
				case v == "":
				case strings.HasPrefix(strings.ToLower(v), "androidapp://"):
					if p := strings.TrimSpace(v[len("androidapp://"):]); pkgRe.MatchString(p) {
						apps = append(apps, p)
					}
				case n < 9:
					n++
					k := "url"
					if n > 1 {
						k = fmt.Sprintf("url%d", n)
					}
					add(k, normalizeURLField("login", k, v), false)
				}
			}
			if len(apps) > 0 {
				add("app", strings.Join(apps, " "), false)
			}
			add("pass", b.Login.Password, true)
			add("totp", b.Login.TOTP, true)
		case b.Type == 3 && b.Card != nil:
			it.Type = "note"
			it.Tags = append(it.Tags, "card")
			add("holder", b.Card.Cardholder, false)
			add("brand", b.Card.Brand, false)
			add("number", b.Card.Number, true)
			if b.Card.ExpMonth != "" || b.Card.ExpYear != "" {
				add("expiry", b.Card.ExpMonth+"/"+b.Card.ExpYear, false)
			}
			add("code", b.Card.Code, true)
		case b.Type == 4 && b.Identity != nil:
			it.Type = "note"
			it.Tags = append(it.Tags, "identity")
			id := b.Identity
			add("name", strings.Join(strings.Fields(id.Title+" "+id.FirstName+" "+id.MiddleName+" "+id.LastName), " "), false)
			add("company", id.Company, false)
			add("email", id.Email, false)
			add("phone", id.Phone, false)
			add("user", id.Username, false)
			add("address", strings.Join(strings.Fields(strings.Join([]string{id.Address1, id.Address2, id.City, id.State, id.PostalCode, id.Country}, " ")), " "), false)
			add("ssn", id.SSN, true)
			add("passport", id.Passport, true)
			add("license", id.License, true)
		case b.Type == 5 && b.SSHKey != nil:
			it.Type = "server"
			it.Tags = append(it.Tags, "ssh-key")
			add("public_key", b.SSHKey.Public, false)
			add("fingerprint", b.SSHKey.Fingerprint, false)
			add("private_key", b.SSHKey.Private, true)
		default:
			it.Type = "note"
		}
		for _, f := range b.Fields {
			if f.Type == 3 { // "linked" fields only point at another field
				continue
			}
			add(f.Name, f.Value, f.Type == 1)
		}
		if err := im.add(it, nil, time.Time{}); err != nil {
			return err
		}
	}
	return nil
}

// ---- text / Markdown files ---------------------------------------------------

func (im *importer) text(data []byte, name string) error {
	files := map[string][]byte{}
	if bytes.HasPrefix(data, []byte("PK")) {
		var err error
		if files, err = zipFiles(data); err != nil {
			return fmt.Errorf("can't read the zip: %v", err)
		}
	} else {
		files[name] = data
	}
	var names []string
	for n := range files {
		l := strings.ToLower(n)
		if strings.HasSuffix(l, ".txt") || strings.HasSuffix(l, ".md") || strings.HasSuffix(l, ".markdown") || (len(files) == 1 && !strings.HasPrefix(l, "__macosx")) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("no .txt or .md files found")
	}
	for _, n := range names {
		b := files[n]
		if !utf8Valid(b) {
			im.warnings = append(im.warnings, "skipped "+path.Base(n)+" (not text)")
			continue
		}
		text := strings.TrimSpace(strings.ReplaceAll(string(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))), "\r\n", "\n"))
		title := strings.TrimSuffix(path.Base(n), path.Ext(n))
		if first, rest, _ := strings.Cut(text, "\n"); strings.HasPrefix(first, "# ") {
			title, text = strings.TrimSpace(strings.TrimPrefix(first, "# ")), strings.TrimSpace(rest)
		}
		if err := im.add(entry.Item{Type: "note", Title: title, Body: text, Tags: []string{"imported"}}, nil, time.Time{}); err != nil {
			return err
		}
	}
	return nil
}

func utf8Valid(b []byte) bool {
	return !bytes.ContainsRune(b, 0) && strings.ToValidUTF8(string(b), "�") == string(b)
}
