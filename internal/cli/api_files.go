package cli

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"vault/internal/blob"
	"vault/internal/entry"
	"vault/internal/vcrypto"
)

// Attachments:
//
//	POST /api/attach?id=<item>&name=<file name>   body: the file (Content-Type: its type)
//	POST /api/detach   {"id": "<item>", "file": "<blob id>"}
//	GET  /api/file?id=<item>&file=<blob id>        the file, decrypted
//
// A file belongs to the item's workspace and is encrypted with its key.
const maxFilesPerItem = 20

func cleanFileName(s string) string {
	s = filepath.Base(strings.ReplaceAll(strings.TrimSpace(s), `\`, "/"))
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '"' {
			return -1
		}
		return r
	}, s)
	if s == "" || s == "." || s == "/" {
		s = "file"
	}
	for len(s) > 120 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}

// safeMime keeps a plain "type/subtype" and drops anything that a browser
// would run as a page (the file is served from the app's own origin).
func safeMime(ct, name string) string {
	m, _, err := mime.ParseMediaType(ct)
	if err != nil || m == "" || m == "application/octet-stream" {
		m = mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		m, _, _ = mime.ParseMediaType(m)
	}
	switch {
	case m == "":
		return "application/octet-stream"
	case strings.Contains(m, "html"), strings.Contains(m, "xml"), strings.Contains(m, "javascript"), m == "image/svg+xml":
		return "application/octet-stream"
	}
	return m
}

func (a *App) apiFiles(r *http.Request, path string, post bool) (any, int, error, bool) {
	switch {
	case path == "attach" && post:
		q := r.URL.Query()
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		v, err := byID(vs, q.Get("id"))
		if err != nil {
			return nil, 0, err, true
		}
		if len(v.Files) >= maxFilesPerItem {
			return nil, 0, badReq("an item can have 20 files at most"), true
		}
		data, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, blob.MaxSize+1))
		if err != nil || len(data) > blob.MaxSize {
			return nil, 0, badReq(blob.ErrTooBig.Error()), true
		}
		if len(data) == 0 {
			return nil, 0, badReq("the file is empty"), true
		}
		name := cleanFileName(q.Get("name"))
		id, err := blob.Write(a.Home, *v.WS, data)
		vcrypto.Wipe(data)
		if err != nil {
			return nil, 0, err, true
		}
		it := v.Item
		it.Files = append(append([]entry.FileRef{}, v.Files...), entry.FileRef{ID: id, Name: name, Mime: safeMime(r.Header.Get("Content-Type"), name), Size: int64(len(data))})
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return nil, 0, err, true
		}
		a.pushInBackground()
		item, err := a.reload(v.ID)
		if err != nil {
			return nil, 0, err, true
		}
		return map[string]any{"item": item, "file": id}, 200, nil, true

	case path == "detach" && post:
		var b struct {
			ID   string `json:"id"`
			File string `json:"file"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		v, err := byID(vs, b.ID)
		if err != nil {
			return nil, 0, err, true
		}
		it := v.Item
		it.Files = nil
		for _, f := range v.Files {
			if f.ID != b.File {
				it.Files = append(it.Files, f)
			}
		}
		if len(it.Files) == len(v.Files) {
			return nil, 0, badReq("that file is not on this item"), true
		}
		// The encrypted file itself stays (the item can come back from the
		// trash or an older version); it is unreadable once the workspace
		// is deleted.
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return nil, 0, err, true
		}
		a.pushInBackground()
		item, err := a.reload(v.ID)
		if err != nil {
			return nil, 0, err, true
		}
		return map[string]any{"item": item}, 200, nil, true

	case path == "file" && !post:
		q := r.URL.Query()
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		v, err := byID(vs, q.Get("id"))
		if err != nil {
			return nil, 0, err, true
		}
		var ref *entry.FileRef
		for i := range v.Files {
			if v.Files[i].ID == q.Get("file") {
				ref = &v.Files[i]
			}
		}
		if ref == nil {
			return nil, 0, &apiErr{404, "not_found", "no such file on this item", nil}, true
		}
		data, err := blob.Read(a.Home, *v.WS, ref.ID)
		if errors.Is(err, blob.ErrMissing) {
			return nil, 0, &apiErr{404, "not_synced", err.Error(), nil}, true
		}
		if err != nil {
			return nil, 0, err, true
		}
		dl := ""
		if q.Get("download") != "" {
			dl = ref.Name
		}
		return &rawResp{data: data, ctype: safeMime(ref.Mime, ref.Name), filename: dl}, 200, nil, true
	}
	return nil, 0, nil, false
}
