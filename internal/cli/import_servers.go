package cli

import (
	"encoding/csv"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"vault/internal/entry"
	"vault/internal/sshx"
	"vault/internal/store"
)

// Importing servers (Servers → Import):
//
//	POST /api/import?kind=servers[&where=…]            body: an SSH config, a CSV or a plain list
//	POST /api/import?kind=sshlocal[&where=…][&keys=1]  this computer's ~/.ssh/config (not in the phone app)
//
// An SSH config is what OpenSSH, Termius and most other SSH apps read and
// write. A CSV needs a first line naming its columns (label, host, port,
// username, password, groups, tags: the Termius template works). A plain
// list is one server a line: "name user@host:port", or just "user@host".
// A server already here (same host, user and port) is skipped.

// sshHost is one server found in an import.
type sshHost struct {
	Name, Host, User string
	Port             int
	KeyFile          string // IdentityFile, as written
	Jump             string // ProxyJump or ProxyCommand: not supported, only reported
	Pass, Key        string
	Tags             []string
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

// looksLikeSSHConfig: does text have a "Host name" line? Not the heading of
// a table that happens to start with a host column ("host<TAB>port<TAB>user",
// "Host Name,Port,User").
func looksLikeSSHConfig(text string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.ContainsAny(l, ",;") {
			continue
		}
		f := strings.Fields(strings.ReplaceAll(l, "=", " "))
		if len(f) < 2 || !strings.EqualFold(f[0], "host") {
			continue
		}
		heading := len(f) >= 3 || strings.Contains(l, "\t")
		for _, c := range f {
			heading = heading && colName(c) != ""
		}
		if !heading {
			return true
		}
	}
	return false
}

// parseSSHConfig reads an OpenSSH client config. include, when set, returns
// the text of an Include line's files.
func parseSSHConfig(text string, include func(pattern string) []string, depth int) ([]sshHost, []string) {
	type block struct {
		names, pats         []string // "Host web prod-*": a name, and a pattern for other blocks' names
		host, user, key, jp string
		port                int
		all                 bool // "Host *": defaults for everything
	}
	var blocks []*block
	var warnings []string
	var cur *block
	skipping := false // inside a Match block
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v := l, ""
		if i := strings.IndexAny(l, " \t="); i > 0 {
			k, v = l[:i], strings.TrimSpace(strings.TrimLeft(l[i:], " \t="))
		}
		if strings.EqualFold(k, "include") && include != nil && depth < 4 {
			for _, pat := range strings.Fields(v) {
				for _, inc := range include(unquote(pat)) {
					hs, ws := parseSSHConfig(inc, include, depth+1)
					warnings = append(warnings, ws...)
					for _, h := range hs {
						b := &block{names: []string{h.Name}, host: h.Host, user: h.User, key: h.KeyFile, jp: h.Jump, port: h.Port}
						blocks = append(blocks, b)
					}
				}
			}
			continue
		}
		lines = append(lines, k+"\x00"+v)
	}
	for _, kv := range lines {
		k, v, _ := strings.Cut(kv, "\x00")
		switch strings.ToLower(k) {
		case "host":
			cur, skipping = &block{}, false
			for _, n := range strings.Fields(v) {
				n = unquote(n)
				if n == "*" {
					cur.all = true
				} else if !strings.ContainsAny(n, "*?!") {
					cur.names = append(cur.names, n)
				} else if !strings.HasPrefix(n, "!") {
					cur.pats = append(cur.pats, n)
				}
			}
			blocks = append(blocks, cur)
		case "match":
			cur, skipping = nil, true
		case "include":
			warnings = append(warnings, "Include "+v+" was not read: import that file too")
		default:
			if cur == nil || skipping {
				continue
			}
			v = unquote(v)
			switch strings.ToLower(k) {
			case "hostname":
				if cur.host == "" {
					cur.host = v
				}
			case "user":
				if cur.user == "" {
					cur.user = v
				}
			case "port":
				if n, err := strconv.Atoi(v); err == nil && cur.port == 0 {
					cur.port = n
				}
			case "identityfile":
				if cur.key == "" {
					cur.key = v
				}
			case "proxyjump", "proxycommand":
				if cur.jp == "" && !strings.EqualFold(v, "none") {
					cur.jp = v
				}
			}
		}
	}
	// A host takes each setting from the first block that has it, among the
	// blocks whose name or pattern fits it (as ssh does).
	fits := func(b *block, n string) bool {
		if b.all {
			return true
		}
		for _, x := range b.names {
			if x == n {
				return true
			}
		}
		for _, p := range b.pats {
			if ok, _ := path.Match(p, n); ok {
				return true
			}
		}
		return false
	}
	var out []sshHost
	seen := map[string]bool{}
	for _, b := range blocks {
		if len(b.names) == 0 || seen[b.names[0]] {
			continue // only patterns, or a name met before
		}
		// "Host web web-eu": two names for one server, the first is kept.
		for _, n := range b.names {
			seen[n] = true
		}
		n := b.names[0]
		// Key files add up in ssh (each is tried): the server's own comes first here.
		h := sshHost{Name: n, KeyFile: b.key}
		for _, o := range blocks {
			if !fits(o, n) {
				continue
			}
			if h.Host == "" {
				h.Host = o.host
			}
			if h.User == "" {
				h.User = o.user
			}
			if h.Port == 0 {
				h.Port = o.port
			}
			if h.KeyFile == "" {
				h.KeyFile = o.key
			}
			if h.Jump == "" {
				h.Jump = o.jp
			}
		}
		if h.Host == "" {
			h.Host = n
		}
		h.Host = strings.ReplaceAll(h.Host, "%h", n)
		out = append(out, h)
	}
	return out, warnings
}

var csvCols = map[string]string{
	"label": "name", "name": "name", "title": "name", "alias": "name",
	"hostnameip": "host", "hostname": "host", "host": "host", "ip": "host", "address": "host", "ipaddress": "host", "server": "host",
	"port": "port", "username": "user", "user": "user", "login": "user",
	"password": "pass", "pass": "pass", "sshkey": "key", "privatekey": "key", "key": "key",
	"groups": "tags", "group": "tags", "folder": "tags", "tags": "tags", "tag": "tags", "protocol": "proto",
}

// colName: which column a heading cell names ("Host Name/IP" → host). Digits
// are kept, so a first row "server1, 10.0.0.1" isn't taken for a heading.
func colName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return csvCols[b.String()]
}

// splitSSHTarget reads "user@host:port" (user and port optional).
func splitSSHTarget(s string) (user, host string, port int) {
	s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s), "ssh://"), "/")
	if u, h, ok := strings.Cut(s, "@"); ok {
		user, s = u, h
	}
	host = s
	if strings.HasPrefix(s, "[") { // [2001:db8::1]:2222
		if end := strings.Index(s, "]"); end > 0 {
			host = s[1:end]
			if n, err := strconv.Atoi(strings.TrimPrefix(s[end+1:], ":")); err == nil {
				port = n
			}
			return
		}
	}
	if h, p, ok := strings.Cut(s, ":"); ok && !strings.Contains(p, ":") {
		if n, err := strconv.Atoi(p); err == nil {
			host, port = h, n
		}
	}
	return
}

// parseServerList reads a CSV with a heading line, or a plain list.
func parseServerList(text string) ([]sshHost, []string) {
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\ufeff")
	var out []sshHost
	var warnings []string
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	sep := ','
	if strings.Count(first, ";") > strings.Count(first, ",") {
		sep = ';'
	} else if strings.Count(first, "\t") > strings.Count(first, ",") {
		sep = '\t'
	}
	rd := csv.NewReader(strings.NewReader(strings.TrimSpace(text)))
	rd.Comma, rd.LazyQuotes, rd.FieldsPerRecord, rd.TrimLeadingSpace = sep, true, -1, true
	rows, err := rd.ReadAll()
	var cols []string
	if err == nil && len(rows) > 1 {
		hasHost := false
		for _, c := range rows[0] {
			n := colName(c)
			cols = append(cols, n)
			hasHost = hasHost || n == "host"
		}
		if !hasHost {
			cols = nil
		}
	}
	if cols != nil { // a CSV with a heading line
		for _, row := range rows[1:] {
			var h sshHost
			proto := ""
			for i, v := range row {
				if i >= len(cols) {
					break
				}
				v = strings.TrimSpace(v)
				switch cols[i] {
				case "name":
					h.Name = v
				case "host":
					u, hh, p := splitSSHTarget(v)
					h.Host = hh
					if u != "" {
						h.User = u
					}
					if p != 0 {
						h.Port = p
					}
				case "port":
					if n, err := strconv.Atoi(v); err == nil {
						h.Port = n
					}
				case "user":
					if v != "" {
						h.User = v
					}
				case "pass":
					h.Pass = v
				case "key":
					h.Key = v
				case "tags":
					h.Tags = append(h.Tags, strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == '/' || r == '|' })...)
				case "proto":
					proto = strings.ToLower(v)
				}
			}
			if h.Host == "" {
				continue
			}
			if proto != "" && proto != "ssh" && proto != "sftp" {
				warnings = append(warnings, firstNonEmptyStr(h.Name, h.Host)+" uses "+proto+", not SSH: skipped")
				continue
			}
			out = append(out, h)
		}
		return out, warnings
	}
	for _, l := range strings.Split(text, "\n") { // a plain list
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		var h sshHost
		parts := strings.FieldsFunc(l, func(r rune) bool { return r == ',' || r == ';' || r == '\t' })
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		switch {
		case len(parts) >= 2: // name, host[, user[, port]]
			h.Name = parts[0]
			h.User, h.Host, h.Port = splitSSHTarget(parts[1])
			if len(parts) > 2 && parts[2] != "" {
				h.User = parts[2]
			}
			if len(parts) > 3 {
				if n, err := strconv.Atoi(parts[3]); err == nil {
					h.Port = n
				}
			}
		default: // "name user@host:port", "ssh user@host -p 2222" or "user@host"
			f := strings.Fields(l)
			if len(f) > 1 && f[0] == "ssh" {
				f = f[1:]
			}
			for i := 0; i < len(f); i++ {
				if f[i] == "-p" && i+1 < len(f) {
					if n, err := strconv.Atoi(f[i+1]); err == nil {
						h.Port = n
					}
					f = append(f[:i], f[i+2:]...)
					break
				}
			}
			if len(f) == 0 {
				continue
			}
			target := f[len(f)-1]
			u, hh, p := splitSSHTarget(target)
			h.User, h.Host = u, hh
			if p != 0 {
				h.Port = p
			}
			if len(f) > 1 {
				h.Name = strings.Join(f[:len(f)-1], " ")
			}
		}
		if h.Host != "" {
			out = append(out, h)
		}
	}
	return out, warnings
}

func firstNonEmptyStr(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func serverKey(host, user string, port int) string {
	if port == 0 {
		port = 22
	}
	if user == "" {
		user = "root"
	}
	return strings.ToLower(strings.Trim(host, "[]")) + "\x00" + user + "\x00" + strconv.Itoa(port)
}

// servers adds the servers found in data. keyDir, when set, is where key
// files named by the config are read from (this computer's ~/.ssh): each
// becomes an SSH key in ONISM and the server uses it.
func (im *importer) servers(data []byte, include func(string) []string, keyDir string) error {
	text := string(data)
	if !utf8Valid(data) || strings.ContainsRune(text, 0) {
		return badReq("that isn't a text file")
	}
	var hosts []sshHost
	var warnings []string
	if looksLikeSSHConfig(text) {
		hosts, warnings = parseSSHConfig(text, include, 0)
	} else {
		hosts, warnings = parseServerList(text)
	}
	im.warnings = append(im.warnings, warnings...)
	if include != nil { // this computer's own config: ssh logs in as the user here when none is named
		if me := os.Getenv("USER"); me != "" {
			for i := range hosts {
				if hosts[i].User == "" {
					hosts[i].User = me
				}
			}
		}
	}
	if len(hosts) == 0 {
		return badReq("no servers found in it. It should be an SSH config (Host lines), a CSV with a heading line that has a host column, or one server a line like: name user@host")
	}
	vs, err := im.a.liveViews()
	if err != nil {
		return err
	}
	have := map[string]bool{}
	keyByPrint := map[string]string{} // fingerprint → sshkey item id
	for _, v := range active(vs) {
		switch v.Type {
		case "server":
			if t, err := sshTargetOf(v); err == nil {
				have[serverKey(t.Host, t.User, t.Port)] = true
			}
		case "sshkey":
			if fp := fieldVal(v, "fingerprint"); fp != "" {
				keyByPrint[fp] = v.ID
			}
		}
	}
	keyOfFile := map[string]string{} // key file → sshkey item id ("" = couldn't be read)
	needKey := 0
	for _, h := range hosts {
		name := firstNonEmptyStr(h.Name, h.Host)
		host := strings.Trim(strings.TrimSpace(h.Host), "[]")
		if h.User == "git" && h.Pass == "" { // github.com and the like: a place to push to, not a server to log in to
			im.skipped++
			continue
		}
		if !sshHostRe.MatchString(host) || strings.HasPrefix(host, "-") || (h.User != "" && !sshUserRe.MatchString(h.User)) || h.Port < 0 || h.Port > 65535 {
			im.warnings = append(im.warnings, name+": its address or user can't be used, skipped")
			continue
		}
		if have[serverKey(host, h.User, h.Port)] {
			im.skipped++
			continue
		}
		have[serverKey(host, h.User, h.Port)] = true
		it := entry.Item{Type: "server", Title: name, Tags: cleanTags(append(h.Tags, "imported"))}
		it.Fields = append(it.Fields, entry.Field{K: "host", V: host})
		if h.User != "" {
			it.Fields = append(it.Fields, entry.Field{K: "user", V: h.User})
		}
		if h.Port != 0 && h.Port != 22 {
			it.Fields = append(it.Fields, entry.Field{K: "port", V: strconv.Itoa(h.Port)})
		}
		if h.Pass != "" {
			it.Fields = append(it.Fields, entry.Field{K: "pass", V: h.Pass, Secret: true})
		}
		if strings.Contains(h.Key, "PRIVATE KEY") {
			it.Fields = append(it.Fields, entry.Field{K: "private_key", V: normalizePEM(h.Key), Secret: true})
		}
		if h.Jump != "" {
			im.warnings = append(im.warnings, name+" is reached through another server ("+h.Jump+"). ONISM connects directly, so it may not answer")
		}
		if h.KeyFile != "" {
			if keyDir == "" {
				needKey++
			} else {
				id, done := keyOfFile[h.KeyFile]
				if !done {
					id = im.keyFromFile(h.KeyFile, keyDir, keyByPrint)
					keyOfFile[h.KeyFile] = id
				}
				if id != "" {
					it.Fields = append(it.Fields, entry.Field{K: "identity", V: id})
				}
			}
		}
		if err := im.add(it, nil, time.Time{}); err != nil {
			return err
		}
	}
	if needKey > 0 {
		im.warnings = append(im.warnings, strconv.Itoa(needKey)+" of them log in with a key file. Add the key under Keys, then choose it on the server's page (SSH key)")
	}
	return nil
}

// keyFromFile brings a private key file into ONISM (or finds it, if it is
// already here) and returns its item id; "" when it can't be read.
func (im *importer) keyFromFile(file, keyDir string, keyByPrint map[string]string) string {
	p := file
	home := filepath.Dir(keyDir)
	switch {
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, p[2:])
	case strings.HasPrefix(p, "%d/"):
		p = filepath.Join(home, p[3:])
	case !filepath.IsAbs(p):
		p = filepath.Join(keyDir, p)
	}
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 64<<10 {
		im.warnings = append(im.warnings, "key file "+file+" wasn't found")
		return ""
	}
	data, err := os.ReadFile(p)
	if err != nil {
		im.warnings = append(im.warnings, "key file "+file+" couldn't be read")
		return ""
	}
	title := filepath.Base(p)
	kp, err := sshx.ImportKey(string(data), "", "onism-"+strings.Trim(sshx.TmuxName("", title), "-"))
	if err != nil {
		im.warnings = append(im.warnings, "key file "+file+" has a passphrase (or isn't a key): add it under Keys, then choose it on the server's page")
		return ""
	}
	if id := keyByPrint[kp.Fingerprint]; id != "" {
		return id
	}
	it := entry.Item{Type: "sshkey", Title: title, Project: im.project, Tags: []string{"imported"}}
	it.SetField(entry.Field{K: "public_key", V: kp.Public})
	it.SetField(entry.Field{K: "fingerprint", V: kp.Fingerprint})
	it.SetField(entry.Field{K: "private_key", V: kp.Private, Secret: true})
	id := store.NewItemID()
	if _, err := im.a.st.Append(im.w, &entry.Payload{Op: entry.OpPut, ItemID: id, Item: &it, TS: im.a.now().UnixMilli()}); err != nil {
		im.warnings = append(im.warnings, "key file "+file+" couldn't be saved")
		return ""
	}
	im.keys++
	keyByPrint[kp.Fingerprint] = id
	return id
}

// localSSHConfig: this computer's ~/.ssh/config, a reader for its Include
// lines, and the folder its key files are in.
func localSSHConfig() (text []byte, include func(string) []string, dir string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, "", badReq("this computer has no home folder to read")
	}
	dir = filepath.Join(home, ".ssh")
	text, err = os.ReadFile(filepath.Join(dir, "config"))
	if err != nil {
		return nil, nil, "", badReq("this computer has no ~/.ssh/config file")
	}
	include = func(pat string) []string {
		switch {
		case strings.HasPrefix(pat, "~/"):
			pat = filepath.Join(home, pat[2:])
		case !filepath.IsAbs(pat):
			pat = filepath.Join(dir, pat)
		}
		files, _ := filepath.Glob(pat)
		sort.Strings(files)
		var out []string
		for _, f := range files {
			if st, err := os.Stat(f); err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
				continue
			}
			if b, err := os.ReadFile(f); err == nil {
				out = append(out, string(b))
			}
		}
		return out
	}
	return text, include, dir, nil
}
