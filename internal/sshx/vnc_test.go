package sshx

import (
	"strings"
	"testing"
)

func TestVNCProbe(t *testing.T) {
	hypr := "@os\nLinux\n@way\nwayland-1\nwayland-1;rm -rf x\n@desk\nHyprland\n@have\npacman\n@ports\n127.0.0.1:631\n0.0.0.0:22\n@end\n"
	p := ParseVNCProbe(hypr)
	if len(p.Wayland) != 1 || len(p.Ports) != 0 || !p.Desktop["hyprland"] {
		t.Fatalf("%+v", p)
	}
	if pl := p.Plan(); pl.Wayvnc || pl.Command != "sudo pacman -S --needed wayvnc" {
		t.Fatalf("no wayvnc: %+v", pl)
	}
	// wayvnc wins over a port that also listens.
	p = ParseVNCProbe(strings.Replace(hypr, "pacman\n@ports", "wayvnc\npacman\n@ports\n[::1]:5901\n127.0.0.1:5900\n*:5900", 1))
	if pl := p.Plan(); !pl.Wayvnc || pl.Display != "wayland-1" || len(p.Ports) != 2 || p.Ports[0] != 5900 {
		t.Fatalf("wayvnc: %+v %v", pl, p.Ports)
	}
	// GNOME can't be shown by wayvnc even when it is installed.
	p = ParseVNCProbe("@os\nLinux\n@way\nwayland-0\n@desk\ngnome-shell\n@have\nwayvnc\napt-get\n@ports\n@end\n")
	if pl := p.Plan(); pl.Wayvnc || pl.Command != "" || !strings.Contains(pl.Why, "GNOME") {
		t.Fatalf("gnome: %+v", pl)
	}
	p = ParseVNCProbe("@os\nLinux\n@way\n@desk\nXorg\n@have\napt-get\n@ports\n@end\n")
	if pl := p.Plan(); !strings.HasPrefix(pl.Command, "sudo apt-get install x11vnc && x11vnc -storepasswd") || !strings.Contains(pl.Command, "-localhost") {
		t.Fatalf("x11: %+v", pl)
	}
	// macOS writes addresses with a dot before the port.
	p = ParseVNCProbe("@os\nDarwin\n@way\n@desk\n/System/Library/WindowServer\n@have\n@ports\n*.5900\n@end\n")
	if pl := p.Plan(); pl.Port != 5900 || !p.Desktop["windowserver"] {
		t.Fatalf("mac: %+v", pl)
	}
	if pl := ParseVNCProbe("").Plan(); pl.Why == "" || pl.Port != 0 || pl.Wayvnc {
		t.Fatalf("nothing: %+v", pl)
	}
	for _, d := range []string{"/run/user/1000/onism-vnc.Ab3dE9"} {
		if !vncDir.MatchString(d) {
			t.Fatal(d)
		}
	}
	for _, d := range []string{"/run/user/1000/onism-vnc.Ab3dE9; id", "onism-vnc.Ab3dE9", "/run/$(id)/onism-vnc.Ab3dE9"} {
		if vncDir.MatchString(d) {
			t.Fatal(d)
		}
	}
}
