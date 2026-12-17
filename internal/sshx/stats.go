package sshx

import (
	"errors"
	"strconv"
	"strings"
)

// StatsCommand prints a Linux server's vitals between two marker lines. It
// only reads; it is also the forced command of the monitor key, so that key
// can't do anything else. (No double quotes: it sits inside command="…".)
//
// New sections go at the end: a server whose monitor key still carries an
// older command sends fewer sections, and those are read as before.
// The network counters are read twice, before and after the CPU's one
// second, each followed by /proc/uptime as its clock.
const StatsCommand = `n1=$(cat /proc/net/dev /proc/uptime 2>/dev/null); ` +
	`echo ONISM-STATS-BEGIN; cat /proc/loadavg; echo ---; cat /proc/meminfo; echo ---; cat /proc/uptime; echo ---; ` +
	`head -n1 /proc/stat; sleep 1; head -n1 /proc/stat; echo ---; df -kP 2>/dev/null; echo ---; nproc 2>/dev/null; echo ---; ` +
	`cat /sys/class/power_supply/BAT*/capacity /sys/class/power_supply/BAT*/status 2>/dev/null; echo ---; uname -n; echo ---; ` +
	`for f in $HOME/.local/state/onism/claude/*.json; do [ -f $f ] && head -c 120000 $f && echo && echo @@@; done 2>/dev/null; echo ---; ` +
	`tmux ls -F '#S' 2>/dev/null; echo ---; ` +
	`(. /etc/os-release && echo $PRETTY_NAME) 2>/dev/null; echo @@@; uname -sr; echo ---; ` +
	`who 2>/dev/null | wc -l; echo ---; echo $n1; echo ---; cat /proc/net/dev /proc/uptime 2>/dev/null; echo ---; ` +
	`ss -tlnpH 2>/dev/null | head -n 80; echo @@@; ` +
	`for p in $(ss -tlnpH 2>/dev/null | grep -o 'pid=[0-9]*' | cut -d= -f2 | sort -u | head -n 40); do echo $p $(readlink /proc/$p/cwd 2>/dev/null); done; ` +
	`echo @@@; echo $HOME; echo ONISM-STATS-END`

// Disk is one mounted filesystem.
type Disk struct {
	Mount string  `json:"mount"`
	Size  int64   `json:"size"` // bytes
	Used  int64   `json:"used"`
	Pct   float64 `json:"pct"`
}

// Stats are a server's vitals.
type Stats struct {
	Host      string  `json:"host"`
	Load1     float64 `json:"load1"`
	Load5     float64 `json:"load5"`
	Load15    float64 `json:"load15"`
	Cores     int     `json:"cores"`
	CPU       float64 `json:"cpu"` // % busy over one second
	MemTotal  int64   `json:"mem_total"`
	MemUsed   int64   `json:"mem_used"`
	MemPct    float64 `json:"mem_pct"`
	SwapTotal int64   `json:"swap_total"`
	SwapUsed  int64   `json:"swap_used"`
	Uptime    int64   `json:"uptime"` // seconds
	Disks     []Disk  `json:"disks"`
	DiskPct   float64 `json:"disk_pct"` // fullest real disk
	Battery   int     `json:"battery"`  // %, -1 = none
	Charging  bool    `json:"charging"`
	OS        string  `json:"os,omitempty"`     // "Ubuntu 24.04.5 LTS"
	Kernel    string  `json:"kernel,omitempty"` // "Linux 6.8.0-45-generic"
	Users     int     `json:"users"`            // people logged in, -1 = not known
	NetRx     float64 `json:"net_rx"`           // bytes a second coming in, -1 = not known
	NetTx     float64 `json:"net_tx"`           // bytes a second going out
	NetRxSum  int64   `json:"net_rx_sum,omitempty"`
	NetTxSum  int64   `json:"net_tx_sum,omitempty"`
	// Old: the server's monitor key still runs an earlier, shorter command.
	Old bool `json:"old,omitempty"`
	// Web: the websites it is running (ports it listens on); WebKnown is
	// false when its monitor key's command is too old to say.
	Web      []WebPort `json:"web,omitempty"`
	WebKnown bool      `json:"web_known,omitempty"`
	// Home: the monitor user's home folder, so a "~/…" folder above can be
	// matched with an absolute one (a Claude session's).
	Home string `json:"home,omitempty"`
	// Claude Code sessions on this computer (from ONISM's hook), and its tmux sessions.
	Claude []ClaudeState `json:"claude,omitempty"`
	Tmux   []string      `json:"tmux,omitempty"`
}

var ErrNoStats = errors.New("the server didn't send stats (is it Linux?)")

// ParseStats reads StatsCommand's output; anything before the begin marker
// (a chatty login script) is ignored.
func ParseStats(out string) (Stats, error) {
	i := strings.Index(out, "ONISM-STATS-BEGIN")
	j := strings.LastIndex(out, "ONISM-STATS-END")
	if i < 0 || j < i {
		return Stats{}, ErrNoStats
	}
	parts := []string{""}
	for _, l := range strings.Split(strings.ReplaceAll(out[i+len("ONISM-STATS-BEGIN"):j], "\r", ""), "\n") {
		if l == "---" {
			parts = append(parts, "")
			continue
		}
		parts[len(parts)-1] += l + "\n"
	}
	if len(parts) < 8 {
		return Stats{}, ErrNoStats
	}
	s := Stats{Battery: -1, Users: -1, NetRx: -1, NetTx: -1, Old: len(parts) < 15}
	if f := strings.Fields(parts[0]); len(f) >= 3 {
		s.Load1, _ = strconv.ParseFloat(f[0], 64)
		s.Load5, _ = strconv.ParseFloat(f[1], 64)
		s.Load15, _ = strconv.ParseFloat(f[2], 64)
	}
	mem := map[string]int64{}
	for _, l := range strings.Split(parts[1], "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			mem[strings.TrimSuffix(f[0], ":")] = n * 1024
		}
	}
	s.MemTotal = mem["MemTotal"]
	avail, ok := mem["MemAvailable"]
	if !ok {
		avail = mem["MemFree"] + mem["Buffers"] + mem["Cached"]
	}
	s.MemUsed = s.MemTotal - avail
	if s.MemTotal > 0 {
		s.MemPct = round1(float64(s.MemUsed) * 100 / float64(s.MemTotal))
	}
	s.SwapTotal = mem["SwapTotal"]
	s.SwapUsed = s.SwapTotal - mem["SwapFree"]
	if f := strings.Fields(parts[2]); len(f) >= 1 {
		up, _ := strconv.ParseFloat(f[0], 64)
		s.Uptime = int64(up)
	}
	var cpus [][]int64
	for _, l := range strings.Split(strings.TrimSpace(parts[3]), "\n") {
		f := strings.Fields(l)
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		var v []int64
		for _, x := range f[1:] {
			n, _ := strconv.ParseInt(x, 10, 64)
			v = append(v, n)
		}
		cpus = append(cpus, v)
	}
	if len(cpus) == 2 {
		idle := func(v []int64) int64 {
			n := v[3]
			if len(v) > 4 {
				n += v[4] // iowait
			}
			return n
		}
		total := func(v []int64) (t int64) {
			for i, x := range v {
				if i < 8 { // guest time is already in user
					t += x
				}
			}
			return
		}
		dt := total(cpus[1]) - total(cpus[0])
		di := idle(cpus[1]) - idle(cpus[0])
		if dt > 0 {
			s.CPU = round1(float64(dt-di) * 100 / float64(dt))
		}
	}
	seenDev := map[string]bool{}
	for _, l := range strings.Split(parts[4], "\n") {
		f := strings.Fields(l)
		if len(f) < 6 || !strings.HasPrefix(f[0], "/") || strings.HasPrefix(f[0], "/dev/loop") {
			continue
		}
		size, _ := strconv.ParseInt(f[1], 10, 64)
		used, _ := strconv.ParseInt(f[2], 10, 64)
		if size <= 0 {
			continue
		}
		mount := strings.Join(f[5:], " ")
		if strings.HasPrefix(mount, "/snap/") || strings.HasPrefix(mount, "/boot/efi") || seenDev[f[0]] {
			continue // a btrfs subvolume shows the same disk again
		}
		seenDev[f[0]] = true
		d := Disk{Mount: mount, Size: size * 1024, Used: used * 1024, Pct: round1(float64(used) * 100 / float64(size))}
		s.Disks = append(s.Disks, d)
		if d.Pct > s.DiskPct {
			s.DiskPct = d.Pct
		}
	}
	s.Cores, _ = strconv.Atoi(strings.TrimSpace(parts[5]))
	if bf := strings.Fields(parts[6]); len(bf) >= 1 {
		if n, err := strconv.Atoi(bf[0]); err == nil {
			s.Battery = n
			s.Charging = len(bf) >= 2 && (bf[1] == "Charging" || bf[1] == "Full" || bf[1] == "Not")
		}
	}
	s.Host = strings.TrimSpace(parts[7])
	if len(parts) >= 10 {
		for _, blob := range strings.Split(parts[8], "@@@") {
			if c, ok := ParseClaudeState(blob); ok {
				s.Claude = append(s.Claude, c)
			}
		}
		for _, l := range strings.Split(parts[9], "\n") {
			if l = strings.TrimSpace(l); l != "" {
				s.Tmux = append(s.Tmux, l)
			}
		}
	}
	if len(parts) >= 14 {
		osk := strings.SplitN(parts[10], "@@@", 2)
		s.OS = strings.TrimSpace(osk[0])
		if len(osk) == 2 {
			s.Kernel = strings.TrimSpace(osk[1])
		}
		if n, err := strconv.Atoi(strings.TrimSpace(parts[11])); err == nil {
			s.Users = n
		}
		rx1, tx1, t1, ok1 := netCounters(parts[12])
		rx2, tx2, t2, ok2 := netCounters(parts[13])
		if ok2 {
			s.NetRxSum, s.NetTxSum = rx2, tx2
		}
		if ok1 && ok2 && t2 > t1 && rx2 >= rx1 && tx2 >= tx1 {
			s.NetRx = float64(int64(float64(rx2-rx1) / (t2 - t1)))
			s.NetTx = float64(int64(float64(tx2-tx1) / (t2 - t1)))
		}
	}
	if len(parts) >= 15 {
		s.Web, s.WebKnown = parsePorts(parts[14]), true
		if ps := strings.Split(parts[14], "@@@"); len(ps) >= 3 {
			if h := strings.TrimSpace(ps[2]); strings.HasPrefix(h, "/") && !strings.ContainsAny(h, "\n\r") {
				s.Home = h
			}
		}
	}
	return s, nil
}

// netCounters adds up the bytes received and sent on every interface but
// loopback in /proc/net/dev text, which is followed by /proc/uptime (the
// clock, in seconds). The text may have lost its line breaks.
func netCounters(text string) (rx, tx int64, at float64, ok bool) {
	f := strings.Fields(text)
	if len(f) < 4 {
		return 0, 0, 0, false
	}
	at, err := strconv.ParseFloat(f[len(f)-2], 64)
	if err != nil {
		return 0, 0, 0, false
	}
	f = f[:len(f)-2]
	for i := 0; i < len(f); i++ {
		c := strings.IndexByte(f[i], ':')
		if c < 0 {
			continue
		}
		name := f[i][:c]
		var nums []int64
		if rest := f[i][c+1:]; rest != "" { // "eth0:123456" with no space
			n, _ := strconv.ParseInt(rest, 10, 64)
			nums = append(nums, n)
		}
		for i+1 < len(f) && len(nums) < 16 && !strings.Contains(f[i+1], ":") {
			n, err := strconv.ParseInt(f[i+1], 10, 64)
			if err != nil {
				break
			}
			nums = append(nums, n)
			i++
		}
		if name == "lo" || len(nums) < 9 {
			continue
		}
		rx += nums[0]
		tx += nums[8]
		ok = true
	}
	return rx, tx, at, ok
}

func round1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }

// MonitorKeyComment marks the monitor key's line in authorized_keys.
const MonitorKeyComment = "onism-monitor"

// MonitorKeyLine is the authorized_keys line for the monitor key: it may
// only run StatsCommand (no shell, no terminal, no forwarding).
func MonitorKeyLine(public string) (string, error) {
	pub, err := CheckPublicLine(public)
	if err != nil {
		return "", err
	}
	f := strings.Fields(pub)
	return `no-port-forwarding,no-X11-forwarding,no-agent-forwarding,no-pty,no-user-rc,command="` + StatsCommand + `" ` + f[0] + " " + f[1] + " " + MonitorKeyComment, nil
}

// InstallMonitorKeyCommand replaces any earlier ONISM monitor key line with
// the one on stdin.
const InstallMonitorKeyCommand = `umask 077; mkdir -p "$HOME/.ssh" && f="$HOME/.ssh/authorized_keys" && touch "$f" && k=$(cat) && ` +
	`{ grep -v ' onism-monitor$' "$f" > "$f.onism-tmp" || true; } && cat "$f.onism-tmp" > "$f" && rm -f "$f.onism-tmp" && ` +
	`printf '%s\n' "$k" >> "$f" && echo ONISM-KEY-OK`

// RemoveMonitorKeyCommand takes the monitor key off the server.
const RemoveMonitorKeyCommand = `f="$HOME/.ssh/authorized_keys"; [ -f "$f" ] || { echo ONISM-KEY-OK; exit 0; }; ` +
	`{ grep -v ' onism-monitor$' "$f" > "$f.onism-tmp" || true; } && cat "$f.onism-tmp" > "$f" && rm -f "$f.onism-tmp" && echo ONISM-KEY-OK`
