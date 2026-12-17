package cli

import (
	"strings"
	"testing"
)

func TestParseSSHConfig(t *testing.T) {
	cfg := `# my servers
Host *
    User deploy
    IdentityFile ~/.ssh/id_ed25519
    ServerAliveInterval 30

Host web web-prod
    HostName 203.0.113.10
    Port 2222

Host db
  HostName=db.internal.example.com
  User "postgres"
  IdentityFile ~/.ssh/db_key
  ProxyJump web

Host *.staging.example.com !bad
    User nobody

Host github.com
    User git

Host plain

Match host something
    User matched

Host web
    HostName 198.51.100.1
Include extra.conf
`
	hs, warn := parseSSHConfig(cfg, func(p string) []string {
		if p != "extra.conf" {
			t.Fatalf("include %q", p)
		}
		return []string{"Host extra\n  HostName %h.example.net\n"}
	}, 0)
	got := map[string]sshHost{}
	var order []string
	for _, h := range hs {
		got[h.Name] = h
		order = append(order, h.Name)
	}
	if strings.Join(order, ",") != "extra,web,db,github.com,plain" {
		t.Fatalf("order %v", order)
	}
	if w := got["web"]; w.Host != "203.0.113.10" || w.Port != 2222 || w.User != "deploy" || w.KeyFile != "~/.ssh/id_ed25519" {
		t.Fatalf("web: %+v", w)
	}
	// "Host *" comes first in the file, so its User wins, as it does in ssh; the key file is the server's own.
	if d := got["db"]; d.Host != "db.internal.example.com" || d.User != "deploy" || d.KeyFile != "~/.ssh/db_key" || d.Jump != "web" || d.Port != 0 {
		t.Fatalf("db: %+v", d)
	}
	// A pattern block gives its settings to the names it fits.
	ps, _ := parseSSHConfig("Host prod-1\n  HostName 10.0.0.1\nHost prod-2 other\n  HostName 10.0.0.2\n  User me\nHost prod-* !prod-9\n  User deploy\n  Port 2222\n  IdentityFile ~/.ssh/prod\n", nil, 0)
	if len(ps) != 2 || ps[0].User != "deploy" || ps[0].Port != 2222 || ps[0].KeyFile != "~/.ssh/prod" || ps[1].User != "me" || ps[1].Port != 2222 {
		t.Fatalf("pattern blocks: %+v", ps)
	}
	if p := got["plain"]; p.Host != "plain" || p.User != "deploy" {
		t.Fatalf("plain: %+v", p)
	}
	if e := got["extra"]; e.Host != "extra.example.net" {
		t.Fatalf("extra: %+v", e)
	}
	if len(warn) != 0 {
		t.Fatalf("warnings: %v", warn)
	}
	// Without a reader, an Include is reported.
	if _, warn := parseSSHConfig("Include other\nHost a\n", nil, 0); len(warn) != 1 || !strings.Contains(warn[0], "Include other") {
		t.Fatalf("include warning: %v", warn)
	}
	if !looksLikeSSHConfig(cfg) || looksLikeSSHConfig("name, host\nweb, 1.2.3.4") || looksLikeSSHConfig("hostname,port\nx,1") {
		t.Fatal("looksLikeSSHConfig")
	}
	// A table whose heading starts with a host column is not a config; a lone "Host server" is.
	if looksLikeSSHConfig("host\tport\tusername\nweb\t22\troot") || looksLikeSSHConfig("Host Name,Port,User\nweb,22,root") || !looksLikeSSHConfig("Host server\n") || !looksLikeSSHConfig("Host web db\n") {
		t.Fatal("looksLikeSSHConfig: table headings")
	}
	// A plain list whose first name looks like a column name keeps its first row.
	ls, _ := parseServerList("server1,10.0.0.1\nserver2,10.0.0.2")
	if len(ls) != 2 || ls[0].Host != "10.0.0.1" || ls[0].Name != "server1" {
		t.Fatalf("plain list with server1: %+v", ls)
	}
	if u, h, p := splitSSHTarget("root@[2001:db8::1]:2222"); u != "root" || h != "2001:db8::1" || p != 2222 {
		t.Fatalf("bracketed IPv6: %q %q %d", u, h, p)
	}
	if u, h, p := splitSSHTarget("ssh://root@host:2222/"); u != "root" || h != "host" || p != 2222 {
		t.Fatalf("ssh url: %q %q %d", u, h, p)
	}
}

func TestParseServerList(t *testing.T) {
	csv := "\ufeffGroups,Label,Tags,Hostname/IP,Protocol,Port,Username,Password,SSH_KEY\r\n" +
		"Work/Prod,Web 1,\"blue, eu\",203.0.113.10,ssh,2222,deploy,s3cret,\r\n" +
		",Router,,192.168.1.1,telnet,23,admin,,\r\n" +
		",,,10.0.0.5,,,,,\r\n"
	hs, warn := parseServerList(csv)
	if len(hs) != 2 || len(warn) != 1 || !strings.Contains(warn[0], "telnet") {
		t.Fatalf("csv: %+v %v", hs, warn)
	}
	if h := hs[0]; h.Name != "Web 1" || h.Host != "203.0.113.10" || h.Port != 2222 || h.User != "deploy" || h.Pass != "s3cret" || strings.Join(h.Tags, "|") != "Work|Prod|blue| eu" {
		t.Fatalf("row 1: %+v", h)
	}
	if h := hs[1]; h.Host != "10.0.0.5" || h.Name != "" || h.Port != 0 {
		t.Fatalf("row 3: %+v", h)
	}
	list := "# my list\ndesktop me@desktop.tail1234.ts.net\nroot@203.0.113.7:2200\n\nssh deploy@web.example.com -p 2222\nOffice box, 10.1.1.4, admin, 22\njust-a-host\n"
	hs, _ = parseServerList(list)
	want := []sshHost{
		{Name: "desktop", User: "me", Host: "desktop.tail1234.ts.net"},
		{User: "root", Host: "203.0.113.7", Port: 2200},
		{User: "deploy", Host: "web.example.com", Port: 2222},
		{Name: "Office box", Host: "10.1.1.4", User: "admin", Port: 22},
		{Host: "just-a-host"},
	}
	if len(hs) != len(want) {
		t.Fatalf("list: %+v", hs)
	}
	for i, w := range want {
		if g := hs[i]; g.Name != w.Name || g.Host != w.Host || g.User != w.User || g.Port != w.Port {
			t.Errorf("line %d: got %+v want %+v", i, g, w)
		}
	}
	if serverKey("Web.Example.com", "", 0) != serverKey("web.example.com", "root", 22) || serverKey("a", "x", 22) == serverKey("a", "y", 22) {
		t.Fatal("serverKey")
	}
}
