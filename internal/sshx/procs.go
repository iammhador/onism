package sshx

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// What is running on a server: the processes using the most CPU and memory.
// CPU is measured over one second (ps only knows a process's average since
// it started, which says nothing about now).

const procSnap = `cat /proc/[0-9]*/stat 2>/dev/null | sed 's/ (.*) / /' | awk '{print $1, $13+$14, $21}'`

// ProcessCommand prints two readings of every process's CPU time a second
// apart, then the process list.
const ProcessCommand = `echo ONISM-PROCS-BEGIN; cat /proc/uptime; ` + procSnap + `; sleep 1; echo ---; cat /proc/uptime; ` + procSnap +
	`; echo ---; getconf CLK_TCK 2>/dev/null || echo 100; echo ---; nproc 2>/dev/null || echo 1; echo ---; grep MemTotal /proc/meminfo; echo ---; ` +
	`ps -eo pid=,comm= 2>/dev/null; echo ---; ps -eo pid=,user:32=,rss=,etimes=,args= 2>/dev/null | cut -c1-360; echo ONISM-PROCS-END`

// Process is one running program.
type Process struct {
	PID   int     `json:"pid"`
	User  string  `json:"user"`
	Name  string  `json:"name"`
	Cmd   string  `json:"cmd"`
	CPU   float64 `json:"cpu"`   // percent of one core, over the last second
	Mem   float64 `json:"mem"`   // percent of the server's memory
	RSS   int64   `json:"rss"`   // bytes
	Age   int64   `json:"age"`   // seconds running
	Start string  `json:"start"` // tells this process from a later one with the same number
}

// ProcessList is the answer to ProcessCommand.
type ProcessList struct {
	Procs []Process `json:"procs"`
	Cores int       `json:"cores"`
	Total int       `json:"total"` // how many processes there are in all
}

func procTicks(sec string) (at float64, ticks map[int]int64, start map[int]string) {
	ticks, start = map[int]int64{}, map[int]string{}
	for i, l := range strings.Split(strings.TrimSpace(sec), "\n") {
		f := strings.Fields(l)
		if i == 0 {
			if len(f) > 0 {
				at, _ = strconv.ParseFloat(f[0], 64)
			}
			continue
		}
		if len(f) < 3 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		n, err2 := strconv.ParseInt(f[1], 10, 64)
		if err != nil || err2 != nil {
			continue
		}
		ticks[pid], start[pid] = n, f[2]
	}
	return
}

// ParseProcesses reads ProcessCommand's output and keeps the top (by CPU
// and by memory, so either order can be shown).
func ParseProcesses(out string, top int) (ProcessList, error) {
	var pl ProcessList
	i := strings.Index(out, "ONISM-PROCS-BEGIN")
	j := strings.LastIndex(out, "ONISM-PROCS-END")
	if i < 0 || j < i {
		return pl, fmt.Errorf("the server didn't list its processes (is it Linux?)")
	}
	sec := strings.Split(out[i+len("ONISM-PROCS-BEGIN"):j], "\n---\n")
	if len(sec) < 7 {
		return pl, fmt.Errorf("the server didn't list its processes (is it Linux?)")
	}
	t1, a, _ := procTicks(sec[0])
	t2, b, start := procTicks(sec[1])
	tck, _ := strconv.ParseFloat(strings.TrimSpace(sec[2]), 64)
	if tck <= 0 {
		tck = 100
	}
	pl.Cores, _ = strconv.Atoi(strings.TrimSpace(sec[3]))
	var memKB float64
	if f := strings.Fields(sec[4]); len(f) >= 2 {
		memKB, _ = strconv.ParseFloat(f[1], 64)
	}
	names := map[int]string{}
	for _, l := range strings.Split(sec[5], "\n") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		if pid, err := strconv.Atoi(f[0]); err == nil {
			names[pid] = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), f[0]))
		}
	}
	dt := t2 - t1
	var all []Process
	for _, l := range strings.Split(sec[6], "\n") {
		f := strings.Fields(l)
		if len(f) < 5 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		rss, err2 := strconv.ParseInt(f[2], 10, 64)
		age, err3 := strconv.ParseInt(f[3], 10, 64)
		if err != nil || err2 != nil || err3 != nil {
			continue
		}
		cmd := strings.Join(f[4:], " ")
		if strings.Contains(cmd, "ONISM-PROCS") {
			continue // this check itself
		}
		p := Process{PID: pid, User: f[1], Name: names[pid], Cmd: cmd, RSS: rss * 1024, Age: age, Start: start[pid]}
		if p.Name == "" {
			p.Name = strings.Trim(f[4], "[]")
		}
		if before, ok := a[pid]; ok && dt > 0 {
			if d := b[pid] - before; d > 0 {
				p.CPU = float64(d) / tck / dt * 100
			}
		}
		if memKB > 0 {
			p.Mem = float64(rss) / memKB * 100
		}
		all = append(all, p)
	}
	if len(all) == 0 {
		return pl, fmt.Errorf("the server didn't list its processes (it needs the ps command from procps)")
	}
	pl.Total = len(all)
	keep := map[int]bool{}
	byCPU := append([]Process(nil), all...)
	sort.SliceStable(byCPU, func(x, y int) bool { return byCPU[x].CPU > byCPU[y].CPU })
	byMem := append([]Process(nil), all...)
	sort.SliceStable(byMem, func(x, y int) bool { return byMem[x].RSS > byMem[y].RSS })
	for _, list := range [][]Process{byCPU, byMem} {
		for k, p := range list {
			if k >= top {
				break
			}
			if !keep[p.PID] {
				keep[p.PID] = true
				pl.Procs = append(pl.Procs, p)
			}
		}
	}
	sort.SliceStable(pl.Procs, func(x, y int) bool { return pl.Procs[x].CPU > pl.Procs[y].CPU })
	return pl, nil
}

// KillCommand stops one process: politely (TERM), or at once (KILL). It
// checks the process is still the one that was listed, and tries sudo when
// the process belongs to someone else. Prints ONISM-GONE when it has
// already ended.
func KillCommand(pid int, start string, force bool) (string, error) {
	if pid < 2 {
		return "", fmt.Errorf("that process can't be stopped from here")
	}
	for _, r := range start {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("bad process")
		}
	}
	if start == "" {
		return "", fmt.Errorf("bad process")
	}
	sig, p := "TERM", strconv.Itoa(pid)
	if force {
		sig = "KILL"
	}
	return `s=$(sed 's/.*) //' /proc/` + p + `/stat 2>/dev/null | cut -d' ' -f20); ` +
		`if [ "$s" != "` + start + `" ]; then echo ONISM-GONE; exit 0; fi; ` +
		`kill -` + sig + ` ` + p + ` 2>&1 || sudo -n kill -` + sig + ` ` + p + ` 2>&1`, nil
}
