// Package demo is the made-up world of the online demo: six servers, their
// websites and a storage bucket, all inside the visitor's browser. ONISM
// talks to it with its normal code (SSH, SFTP, VNC, HTTPS), but nothing here
// runs a command, opens a file of the computer or reaches the network.
//
// Only cmd/demo uses it. It is not in the app people install.
package demo

import (
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// World is everything ONISM can reach in the demo.
type World struct {
	Hosts map[string]*Host // by address
	List  []*Host
	Sites []Site
}

// Host is one made-up server.
type Host struct {
	Name, Addr, Title, Where string
	OS, Kernel, User, Home   string
	Desktop                  bool
	Cores                    int
	CPU, Mem, Disk           float64 // percent, around which it moves
	MemGB, DiskGB            float64
	UpDays                   int
	Procs                    []Proc
	Docker                   []Box
	Units                    []Unit
	Web                      []string // "port program folder"
	Claude                   bool

	disk *tree
	mu   sync.Mutex
	once sync.Once
	cfg  *ssh.ServerConfig
	boot time.Time

	answered time.Time // when the visitor answered the waiting Claude session
	clean    bool      // the changes there were committed or thrown away
}

type Proc struct {
	PID  int
	User string
	Name string
	Cmd  string
	CPU  float64
	MB   int
}

type Box struct{ ID, Name, Image, Ports, Up string }

type Unit struct{ Name, Active, Sub, Desc string }

// Site is a website ONISM watches.
type Site struct {
	Title, URL   string
	Where        string
	Cert, Domain int // days left
}

const day = 24 * time.Hour

// NewWorld is the Northbeam studio: a small web studio that doesn't exist.
func NewWorld() *World {
	base := []Proc{
		{1, "root", "systemd", "/sbin/init", 0, 12},
		{412, "root", "sshd", "sshd: /usr/sbin/sshd -D", 0.1, 8},
		{418, "root", "systemd-journal", "/usr/lib/systemd/systemd-journald", 0.2, 31},
	}
	units := []Unit{
		{"ssh.service", "active", "running", "OpenBSD Secure Shell server"},
		{"cron.service", "active", "running", "Regular background program processing daemon"},
		{"systemd-journald.service", "active", "running", "Journal Service"},
		{"unattended-upgrades.service", "active", "running", "Unattended Upgrades Shutdown"},
	}
	hosts := []*Host{
		{Name: "web1", Title: "Client websites", Where: "work", OS: "Debian GNU/Linux 13 (trixie)", Kernel: "6.12.48", Cores: 4, CPU: 12, Mem: 43, Disk: 61, MemGB: 8, DiskGB: 80, UpDays: 41,
			Procs:  append(base[:3:3], Proc{901, "root", "nginx", "nginx: master process /usr/sbin/nginx", 0, 6}, Proc{902, "www-data", "nginx", "nginx: worker process", 3.1, 22}, Proc{1204, "deploy", "node", "node /home/deploy/harbour-cafe/server.js", 7.4, 148}, Proc{1311, "deploy", "node", "node /home/deploy/booking/server.js", 2.2, 96}),
			Docker: []Box{{"4f1c9a7be210", "umami", "umami:latest", "127.0.0.1:3100->3000/tcp", "Up 6 days"}, {"a82d03e5c7f9", "redis", "redis:8-alpine", "6379/tcp", "Up 41 days"}},
			Units:  append(units[:4:4], Unit{"nginx.service", "active", "running", "A high performance web server"}, Unit{"harbour-cafe.service", "active", "running", "Harbour Café website"}, Unit{"booking.service", "active", "running", "Table bookings"}),
			Web:    []string{"80 nginx /etc/nginx", "443 nginx /etc/nginx", "3000 node /home/deploy/harbour-cafe", "3001 node /home/deploy/booking"}},
		{Name: "shop1", Title: "Oak Bikes shop server", Where: "work/oak-bikes", OS: "Ubuntu 24.04.5 LTS", Kernel: "6.8.0-85-generic", Cores: 8, CPU: 34, Mem: 66, Disk: 72, MemGB: 16, DiskGB: 160, UpDays: 18,
			Procs:  append(base[:3:3], Proc{880, "mysql", "mariadbd", "/usr/sbin/mariadbd", 18.2, 2340}, Proc{990, "www-data", "php-fpm8.3", "php-fpm: pool shop", 41.0, 310}, Proc{991, "www-data", "php-fpm8.3", "php-fpm: pool shop", 22.5, 288}, Proc{1002, "www-data", "nginx", "nginx: worker process", 4.8, 28}),
			Docker: []Box{{"c19be44a0d37", "search", "meilisearch:v1.22", "127.0.0.1:7700->7700/tcp", "Up 18 days"}, {"e5570ff1b2c8", "mailhog", "mailhog:latest", "", "Exited (0) 3 days ago"}},
			Units:  append(units[:4:4], Unit{"nginx.service", "active", "running", "A high performance web server"}, Unit{"php8.3-fpm.service", "active", "running", "The PHP 8.3 FastCGI Process Manager"}, Unit{"mariadb.service", "active", "running", "MariaDB database server"}, Unit{"shop-feed.service", "failed", "failed", "Product feed for search engines"}),
			Web:    []string{"80 nginx /etc/nginx", "443 nginx /etc/nginx"}},
		{Name: "web2", Title: "Fern Yoga website", Where: "work/fern-yoga", OS: "Debian GNU/Linux 13 (trixie)", Kernel: "6.12.48", Cores: 2, CPU: 9, Mem: 48, Disk: 37, MemGB: 4, DiskGB: 60, UpDays: 12,
			Procs: append(base[:3:3], Proc{700, "www-data", "caddy", "/usr/bin/caddy run --config /etc/caddy/Caddyfile", 2.0, 44}, Proc{733, "deploy", "ghost", "node /home/deploy/fern-yoga/current/index.js", 5.5, 210}),
			Units: append(units[:4:4], Unit{"caddy.service", "active", "running", "Caddy"}, Unit{"ghost.service", "active", "running", "Fern Yoga website"}),
			Web:   []string{"443 caddy /etc/caddy", "2368 node /home/deploy/fern-yoga"}},
		{Name: "db1", Title: "Database", Where: "work", OS: "Ubuntu 24.04.5 LTS", Kernel: "6.8.0-85-generic", Cores: 8, CPU: 27, Mem: 70, Disk: 58, MemGB: 32, DiskGB: 400, UpDays: 74,
			Procs: append(base[:3:3], Proc{640, "postgres", "postgres", "/usr/lib/postgresql/17/bin/postgres -D /var/lib/postgresql/17/main", 12.5, 8200}, Proc{655, "postgres", "postgres", "postgres: 17/main: checkpointer", 1.1, 640}),
			Units: append(units[:4:4], Unit{"postgresql@17-main.service", "active", "running", "PostgreSQL Cluster 17-main"}, Unit{"backup.service", "inactive", "dead", "Nightly database copy"})},
		{Name: "mail1", Title: "Mail", Where: "work", OS: "Debian GNU/Linux 13 (trixie)", Kernel: "6.12.48", Cores: 2, CPU: 6, Mem: 38, Disk: 38, MemGB: 4, DiskGB: 40, UpDays: 96,
			Procs: append(base[:3:3], Proc{520, "root", "master", "/usr/lib/postfix/sbin/master -w", 0.3, 14}, Proc{541, "dovecot", "dovecot", "dovecot/imap-login", 0.6, 18}, Proc{560, "_rspamd", "rspamd", "rspamd: normal process", 2.4, 180}),
			Units: append(units[:4:4], Unit{"postfix.service", "active", "running", "Postfix Mail Transport Agent"}, Unit{"dovecot.service", "active", "running", "Dovecot IMAP/POP3 email server"}, Unit{"rspamd.service", "active", "running", "rapid spam filtering system"})},
		{Name: "studio", Title: "Studio computer", Where: "work", OS: "Fedora Linux 43", Kernel: "6.17.4-300.fc43", Cores: 12, CPU: 21, Mem: 35, Disk: 44, MemGB: 32, DiskGB: 1000, UpDays: 3, Desktop: true, Claude: true,
			Procs: append(base[:3:3], Proc{2101, "deploy", "firefox", "/usr/lib64/firefox/firefox", 9.8, 1480}, Proc{2300, "deploy", "code", "/usr/share/code/code", 6.1, 920}, Proc{2420, "deploy", "claude", "claude", 3.4, 310}, Proc{2512, "deploy", "node", "node server.js", 1.7, 88}),
			Units: append(units[:3:3], Unit{"gdm.service", "active", "running", "GNOME Display Manager"}, Unit{"bluetooth.service", "active", "running", "Bluetooth service"}),
			Web:   []string{"8000 node /home/deploy/booking"}},
	}
	w := &World{Hosts: map[string]*Host{}, List: hosts, Sites: []Site{
		{"Harbour Café", "https://harbourcafe.example", "work/harbour-cafe", 61, 204}, {"Oak Bikes", "https://oakbikes.example", "work/oak-bikes", 34, 118}, {"Fern Yoga", "https://fernyoga.example", "work/fern-yoga", 77, 9},
	}}
	for _, h := range hosts {
		h.User, h.Home, h.Addr = "deploy", "/home/deploy", h.Name+".northbeam.example"
		h.boot = time.Now().Add(-time.Duration(h.UpDays)*day - 5*time.Hour)
		h.fill()
		w.Hosts[h.Addr] = h
	}
	return w
}

func (h *Host) fill() {
	t := newTree()
	h.disk = t
	t.mkdirLocked(h.Home, h.boot)
	for _, d := range []string{"/etc", "/var/log", "/tmp", "/srv", "/usr/bin"} {
		t.mkdirLocked(d, h.boot)
	}
	t.add("/etc/hostname", h.Name+"\n", 90*day)
	t.add("/etc/os-release", "PRETTY_NAME=\""+h.OS+"\"\n", 90*day)
	home := h.Home + "/"
	t.add(home+"notes.txt", "Northbeam, "+h.Title+"\n\nUpdates install by themselves every night.\nBackups: db1, every night at 03:00.\nAsk Iris before a restart on a Friday.\n", 6*day)
	site := func(dir, title string) {
		d := home + dir + "/"
		t.add(d+"index.html", "<!doctype html>\n<html lang=\"en\">\n<title>"+title+"</title>\n<link rel=\"stylesheet\" href=\"style.css\">\n<h1>"+title+"</h1>\n<p>Open every day, 8 to 18.</p>\n</html>\n", 2*day)
		t.add(d+"style.css", "body {\n  font: 18px/1.5 system-ui;\n  max-width: 60ch;\n  margin: 3rem auto;\n}\n", 9*day)
		t.add(d+"server.js", serverJS, 3*day)
		t.add(d+"check.py", checkPy, 20*day)
		t.add(d+"README.md", "# "+title+"\n\nStart it with `node server.js`.\nCheck every page with `python3 check.py`.\n", 12*day)
		t.add(d+"access.log", accessLog, 4*time.Minute)
		t.mkdirLocked(d+"photos", time.Now().Add(-8*day))
		t.mkdirLocked(d+"menu", time.Now().Add(-8*day))
	}
	switch h.Name {
	case "web1":
		site("harbour-cafe", "Harbour Café")
		site("booking", "Table bookings")
		t.add("/etc/nginx/nginx.conf", "worker_processes auto;\nevents { worker_connections 1024; }\nhttp {\n  include mime.types;\n  include sites/*;\n}\n", 41*day)
	case "shop1":
		site("shop", "Oak Bikes")
	case "web2":
		site("fern-yoga", "Fern Yoga")
	case "studio":
		site("booking", "Table bookings")
		site("harbour-cafe", "Harbour Café")
		t.add(home+"Documents/brief.md", "# Harbour Café\n\n- Menu page: 24 dishes, 2 languages\n- The booking form sends a mail to the café\n- Launch: Friday 10:00\n", day)
	case "db1":
		t.add("/srv/backup/shop-monday.sql.gz", strings.Repeat("\x1f\x8b\x00demo", 900), 2*day)
		t.add("/srv/backup/shop-tuesday.sql.gz", strings.Repeat("\x1f\x8b\x00demo", 910), day)
	}
}

// wave moves a number a little around its middle, so the rings live.
func wave(mid, by, secs float64) float64 {
	return around(mid, by, float64(time.Now().UnixMilli())/1000/secs)
}

func around(mid, by, t float64) float64 {
	return math.Max(0.5, math.Min(99, mid+by*math.Sin(t)+by/2*math.Sin(t*2.7+mid)))
}

func (h *Host) up() time.Duration { return time.Since(h.boot) }

func (h *Host) uptimeLine() string {
	c := wave(h.CPU, 5, 7) / 100 * float64(h.Cores)
	u := h.up()
	return fmt.Sprintf(" %s up %d days, %2d:%02d,  1 user,  load average: %.2f, %.2f, %.2f", time.Now().Format("15:04:05"), int(u/day), int(u%day/time.Hour), int(u%time.Hour/time.Minute), c, c*.93, c*.9)
}

func (h *Host) df() string {
	kb := int64(h.DiskGB * 1024 * 1024)
	used := int64(float64(kb) * h.Disk / 100)
	return fmt.Sprintf("Filesystem      Size  Used Avail Use%% Mounted on\n/dev/vda1      %4.0fG %4.0fG %4.0fG  %2.0f%% /", h.DiskGB, h.DiskGB*h.Disk/100, h.DiskGB*(100-h.Disk)/100, float64(used)*100/float64(kb))
}

func (h *Host) free() string {
	m := h.MemGB * 1024
	u := m * wave(h.Mem, 1.5, 40) / 100
	return fmt.Sprintf("               total        used        free   available\nMem:      %8.0fMi  %8.0fMi  %8.0fMi  %8.0fMi\nSwap:         2048Mi       120Mi      1928Mi", m, u, (m-u)*.4, m-u)
}

func (h *Host) psText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var b strings.Builder
	b.WriteString("    PID USER      %CPU   MEM MB COMMAND\n")
	for _, p := range h.Procs {
		fmt.Fprintf(&b, "%7d %-9s %4.1f %8d %s\n", p.PID, p.User, p.CPU, p.MB, p.Cmd)
	}
	return b.String()
}

func listing(list []os.FileInfo, user string, long, all bool) string {
	var b strings.Builder
	for _, f := range list {
		if strings.HasPrefix(f.Name(), ".") && !all {
			continue
		}
		n := f.Name()
		if f.IsDir() {
			n = blue + n + off
		}
		if long {
			fmt.Fprintf(&b, "%s 1 %s %s %7d %s %s\n", f.Mode(), user, user, f.Size(), f.ModTime().Format("Jan _2 15:04"), n)
		} else {
			b.WriteString(n + "  ")
		}
	}
	return strings.TrimRight(b.String(), " ")
}

const serverJS = `import http from "node:http";

// Takes a table booking and answers with a number.
http.createServer((req, res) => {
  if (req.method === "POST" && req.url === "/booking") {
    res.writeHead(201).end("Booked\n");
    return;
  }
  res.writeHead(200, { "Content-Type": "text/html" }).end("<h1>Hello</h1>");
}).listen(3000, "127.0.0.1");
`

const checkPy = `for page in ("/", "/menu", "/menu/el", "/booking"):
    print(page, 200)
`

const checkRun = "\x1b[32m✓\x1b[0m /          200  38 ms\n\x1b[32m✓\x1b[0m /menu      200  41 ms\n\x1b[32m✓\x1b[0m /menu/el   200  44 ms\n\x1b[32m✓\x1b[0m /booking   200  52 ms\n\n4 pages, all good"

const accessLog = `198.51.100.24 - "GET /" 200
198.51.100.24 - "GET /menu" 200
203.0.113.9 - "GET /photos/terrace.jpg" 200
198.51.100.24 - "POST /booking" 201
203.0.113.77 - "GET /menu/el" 200
`

const claudeSample = "\x1b[2mAn example of a Claude Code session. Claude isn't in this demo, so it doesn't answer.\x1b[0m\n\n" +
	"> Add the opening hours to the booking form\n\n" +
	"\x1b[32m●\x1b[0m Read(server.js)\n\x1b[32m●\x1b[0m Update(index.html)\n  ⎿ 3 lines added, 1 removed\n\n" +
	"\x1b[32m●\x1b[0m The form now shows the opening hours, and refuses a time when\n  the café is closed. Shall I also add it to the Greek menu page?\n\n"
