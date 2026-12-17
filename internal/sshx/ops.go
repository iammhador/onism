package sshx

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Read-only server views: Docker containers, systemd services and a
// security check. Each is one fixed command; parsing happens here.

// DockerCommand lists containers as JSON lines.
const DockerCommand = `if ! command -v docker >/dev/null 2>&1; then echo ONISM-NO-DOCKER; exit 0; fi; ` +
	`docker ps -a --format '{{json .}}' 2>&1 || sudo -n docker ps -a --format '{{json .}}' 2>&1`

// Container is one Docker container.
type Container struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"`  // running, exited, …
	Status  string `json:"status"` // "Up 3 hours"
	Ports   string `json:"ports"`
	Created string `json:"created"`
}

// ParseDocker: containers, or a message (no Docker, no permission).
func ParseDocker(out string) ([]Container, string) {
	if strings.Contains(out, "ONISM-NO-DOCKER") {
		return nil, "Docker isn't installed on this server."
	}
	var cs []Container
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "{") {
			continue
		}
		var x struct {
			ID, Names, Image, State, Status, Ports, RunningFor string
		}
		if json.Unmarshal([]byte(l), &x) != nil {
			continue
		}
		cs = append(cs, Container{ID: x.ID, Name: x.Names, Image: x.Image, State: x.State, Status: x.Status, Ports: x.Ports, Created: x.RunningFor})
	}
	if cs == nil {
		if strings.Contains(out, "permission denied") {
			return nil, "This user can't use Docker. Add it to the docker group (sudo usermod -aG docker USER) or connect as root."
		}
		return []Container{}, ""
	}
	return cs, ""
}

// ServicesCommand lists systemd services.
const ServicesCommand = `if ! command -v systemctl >/dev/null 2>&1; then echo ONISM-NO-SYSTEMD; exit 0; fi; ` +
	`systemctl list-units --type=service --all --no-legend --no-pager --plain 2>/dev/null | head -n 600`

// Service is one systemd service.
type Service struct {
	Name   string `json:"name"`
	Load   string `json:"load"`
	Active string `json:"active"` // active, failed, inactive
	Sub    string `json:"sub"`    // running, exited, dead
	Desc   string `json:"desc"`
}

func ParseServices(out string) ([]Service, string) {
	if strings.Contains(out, "ONISM-NO-SYSTEMD") {
		return nil, "This server doesn't use systemd."
	}
	ss := []Service{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(strings.TrimLeft(l, "●* "))
		if len(f) < 4 || !strings.HasSuffix(f[0], ".service") || f[1] == "not-found" {
			continue
		}
		ss = append(ss, Service{Name: f[0], Load: f[1], Active: f[2], Sub: f[3], Desc: strings.Join(f[4:], " ")})
	}
	return ss, ""
}

// UnitNameOK: a plain unit or container name, safe to put in a command.
func UnitNameOK(s string) bool {
	if s == "" || len(s) > 200 || strings.HasPrefix(s, "-") {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-@:", c)) {
			return false
		}
	}
	return true
}

// SecurityCommand gathers a quick, read-only security picture.
const SecurityCommand = `echo ONISM-SEC-BEGIN; ` +
	`echo '## pm'; if command -v apt >/dev/null 2>&1; then echo apt; elif command -v dnf >/dev/null 2>&1; then echo dnf; elif command -v pacman >/dev/null 2>&1; then echo pacman; elif command -v apk >/dev/null 2>&1; then echo apk; else echo none; fi; ` +
	`echo '## updates'; if command -v apt >/dev/null 2>&1; then apt list --upgradable 2>/dev/null | grep -c upgradable; elif command -v dnf >/dev/null 2>&1; then dnf -q check-update 2>/dev/null | grep -c '^[A-Za-z0-9]'; elif command -v checkupdates >/dev/null 2>&1; then checkupdates 2>/dev/null | wc -l; elif command -v pacman >/dev/null 2>&1; then pacman -Qu 2>/dev/null | wc -l; else echo -1; fi; ` +
	`echo '## secupdates'; if command -v apt >/dev/null 2>&1; then apt list --upgradable 2>/dev/null | grep -ci -- '-security'; else echo -1; fi; ` +
	`echo '## reboot'; if [ -f /var/run/reboot-required ]; then echo yes; else echo no; fi; ` +
	`echo '## failed'; n=$(journalctl -u ssh -u sshd --since '24 hours ago' --no-pager -q 2>/dev/null | grep -cE 'Failed password|Invalid user|authentication failure'); ` +
	`if [ -z "$n" ] || [ "$n" = 0 ]; then if [ -r /var/log/auth.log ]; then n=$(grep -cE 'Failed password|Invalid user' /var/log/auth.log 2>/dev/null); fi; fi; echo "${n:--1}"; ` +
	`echo '## ports'; (ss -tlnH 2>/dev/null || netstat -tln 2>/dev/null | tail -n +3) | awk '{print $4}' | sort -u | head -n 60; ` +
	`echo '## sshd'; (sshd -T 2>/dev/null || cat /etc/ssh/sshd_config.d/*.conf /etc/ssh/sshd_config 2>/dev/null) | grep -iE '^[[:space:]]*(passwordauthentication|permitrootlogin|pubkeyauthentication)[[:space:]]'; ` +
	`echo '## fail2ban'; if command -v fail2ban-client >/dev/null 2>&1; then echo yes; else echo no; fi; ` +
	`echo '## firewall'; if command -v ufw >/dev/null 2>&1; then (ufw status 2>/dev/null || sudo -n ufw status 2>/dev/null) | head -n1; elif command -v firewall-cmd >/dev/null 2>&1; then firewall-cmd --state 2>/dev/null; else echo unknown; fi; ` +
	`echo '## os'; (. /etc/os-release 2>/dev/null; echo "$PRETTY_NAME"); ` +
	`echo '## whoami'; id -u; ` +
	`echo ONISM-SEC-END`

// Finding is one line of the security check.
type Finding struct {
	Level string `json:"level"` // ok, warn, bad
	Text  string `json:"text"`
	Fix   string `json:"fix,omitempty"`   // a command to run in a terminal
	Label string `json:"label,omitempty"` // the fix button's words
}

// Security is the parsed check.
type Security struct {
	OS              string    `json:"os"`
	PM              string    `json:"pm"`
	Updates         int       `json:"updates"`
	SecurityUpdates int       `json:"security_updates"`
	Reboot          bool      `json:"reboot"`
	FailedLogins    int       `json:"failed_logins"`
	Ports           []string  `json:"ports"`
	PasswordAuth    string    `json:"password_auth"`
	RootLogin       string    `json:"root_login"`
	Fail2ban        bool      `json:"fail2ban"`
	Firewall        string    `json:"firewall"`
	Root            bool      `json:"root"`
	Findings        []Finding `json:"findings"`
}

// ParseSecurity reads SecurityCommand's output. keyLoginWorks: ONISM can
// log in with a key, so turning password logins off won't lock anyone out.
func ParseSecurity(out string, keyLoginWorks bool) (Security, bool) {
	i := strings.Index(out, "ONISM-SEC-BEGIN")
	j := strings.LastIndex(out, "ONISM-SEC-END")
	if i < 0 || j < i {
		return Security{}, false
	}
	sec := map[string][]string{}
	cur := ""
	for _, l := range strings.Split(strings.ReplaceAll(out[i:j], "\r", ""), "\n") {
		if strings.HasPrefix(l, "## ") {
			cur = strings.TrimPrefix(l, "## ")
			continue
		}
		if cur != "" && strings.TrimSpace(l) != "" {
			sec[cur] = append(sec[cur], strings.TrimSpace(l))
		}
	}
	first := func(k string) string {
		if v := sec[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	num := func(k string) int {
		n, err := strconv.Atoi(first(k))
		if err != nil {
			return -1
		}
		return n
	}
	s := Security{OS: first("os"), PM: first("pm"), Updates: num("updates"), SecurityUpdates: num("secupdates"), Reboot: first("reboot") == "yes",
		FailedLogins: num("failed"), Ports: sec["ports"], Fail2ban: first("fail2ban") == "yes", Firewall: first("firewall"), Root: first("whoami") == "0",
		PasswordAuth: "?", RootLogin: "?"}
	if s.Ports == nil {
		s.Ports = []string{}
	}
	for _, l := range sec["sshd"] { // the first setting wins, as in sshd
		f := strings.Fields(strings.ToLower(l))
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "passwordauthentication":
			if s.PasswordAuth == "?" {
				s.PasswordAuth = f[1]
			}
		case "permitrootlogin":
			if s.RootLogin == "?" {
				s.RootLogin = f[1]
			}
		}
	}
	if s.PasswordAuth == "?" && len(sec["sshd"]) > 0 {
		s.PasswordAuth = "yes" // OpenSSH's default
	}
	sudo := "sudo "
	if s.Root {
		sudo = ""
	}
	add := func(level, text, fix, label string) {
		s.Findings = append(s.Findings, Finding{Level: level, Text: text, Fix: fix, Label: label})
	}
	upd := map[string]string{"apt": sudo + "apt update && " + sudo + "apt upgrade", "dnf": sudo + "dnf upgrade", "pacman": sudo + "pacman -Syu", "apk": sudo + "apk upgrade"}[s.PM]
	switch {
	case s.SecurityUpdates > 0:
		add("bad", strconv.Itoa(s.SecurityUpdates)+" security updates waiting ("+strconv.Itoa(s.Updates)+" updates in all)", upd, "Update")
	case s.Updates > 0:
		add("warn", strconv.Itoa(s.Updates)+" updates waiting", upd, "Update")
	case s.Updates == 0:
		add("ok", "Up to date", "", "")
	}
	if s.Reboot {
		add("warn", "A restart is needed to finish updates", sudo+"reboot", "Restart")
	}
	switch {
	case s.PasswordAuth == "yes" && keyLoginWorks:
		add("bad", "Password logins are allowed: bots try passwords all day. ONISM logs in with a key, so you can turn them off.",
			sudo+`sed -i -E 's/^[#[:space:]]*PasswordAuthentication[[:space:]].*/PasswordAuthentication no/' /etc/ssh/sshd_config && `+sudo+`sshd -t && (`+sudo+`systemctl reload ssh 2>/dev/null || `+sudo+`systemctl reload sshd)`, "Turn off password logins")
	case s.PasswordAuth == "yes":
		add("warn", "Password logins are allowed. Set up an SSH key for this server first (Servers → Keys), then ONISM offers to turn them off.", "", "")
	case s.PasswordAuth == "no":
		add("ok", "Password logins are off (keys only)", "", "")
	}
	switch s.RootLogin {
	case "yes":
		add("warn", "root can log in with a password", sudo+`sed -i -E 's/^[#[:space:]]*PermitRootLogin[[:space:]].*/PermitRootLogin prohibit-password/' /etc/ssh/sshd_config && `+sudo+`sshd -t && (`+sudo+`systemctl reload ssh 2>/dev/null || `+sudo+`systemctl reload sshd)`, "Keys only for root")
	case "no", "prohibit-password", "without-password":
		add("ok", "root can't log in with a password", "", "")
	}
	switch {
	case s.FailedLogins > 50:
		add("warn", strconv.Itoa(s.FailedLogins)+" failed SSH logins in the last 24 hours", "", "")
	case s.FailedLogins >= 0:
		add("ok", strconv.Itoa(s.FailedLogins)+" failed SSH logins in the last 24 hours", "", "")
	}
	if !s.Fail2ban {
		inst := map[string]string{"apt": sudo + "apt install fail2ban", "dnf": sudo + "dnf install fail2ban", "pacman": sudo + "pacman -S fail2ban"}[s.PM]
		add("warn", "fail2ban isn't installed (it blocks addresses that keep guessing passwords)", inst, "Install fail2ban")
	} else {
		add("ok", "fail2ban is installed", "", "")
	}
	fw := strings.ToLower(s.Firewall)
	switch {
	case strings.Contains(fw, "inactive") || fw == "not running":
		add("warn", "The firewall is off", "", "")
	case strings.Contains(fw, "active") || fw == "running":
		add("ok", "The firewall is on", "", "")
	}
	open := 0
	for _, p := range s.Ports {
		if !strings.HasPrefix(p, "127.") && !strings.HasPrefix(p, "[::1]") && !strings.HasPrefix(p, "::1") {
			open++
		}
	}
	add("ok", strconv.Itoa(open)+" ports open to the network", "", "")
	return s, true
}
