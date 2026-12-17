package desktop

import (
	"errors"
	"strings"
	"testing"
)

func only(progs ...string) func(string) (string, error) {
	return func(p string) (string, error) {
		for _, x := range progs {
			if x == p {
				return "/usr/bin/" + p, nil
			}
		}
		return "", errors.New("not found")
	}
}

func TestMissing(t *testing.T) {
	for _, c := range []struct {
		prog string
		have []string
		want string
	}{
		{"wl-copy", []string{"pacman"}, "sudo pacman -S wl-clipboard"},
		{"wl-copy", []string{"apt-get"}, "sudo apt install wl-clipboard"},
		{"xclip", []string{"dnf"}, "sudo dnf install xclip"},
		{"wtype", []string{"zypper"}, "sudo zypper install wtype"},
		{"notify-send", []string{"apt-get"}, "sudo apt install libnotify-bin"},
		{"notify-send", []string{"zypper"}, "sudo zypper install libnotify-tools"},
		{"notify-send", []string{"dnf"}, "sudo dnf install libnotify"},
		{"ssh", []string{"dnf"}, "sudo dnf install openssh-clients"},
		{"ssh", []string{"apt-get", "dnf"}, "sudo dnf install openssh-clients"}, // apt is an extra on Fedora
		{"xclip", nil, "Install the package xclip with"},
	} {
		if got := missing(c.prog, only(c.have...)); !strings.Contains(got, c.want) || !strings.HasPrefix(got, c.prog+" is not installed") {
			t.Errorf("%s with %v: %q, want %q", c.prog, c.have, got, c.want)
		}
	}
}

func TestTerminal(t *testing.T) {
	ssh := []string{"ssh", "me@203.0.113.10"}
	for _, c := range []struct {
		preferred string
		have      []string
		want      string
	}{
		{"", []string{"xdg-terminal-exec", "uwsm-app", "omarchy-shell"}, "/usr/bin/uwsm-app -- xdg-terminal-exec --app-id=org.omarchy.terminal --title=T -e ssh me@203.0.113.10"},
		{"", []string{"xdg-terminal-exec", "gnome-terminal"}, "xdg-terminal-exec ssh me@203.0.113.10"},
		{"", []string{"gnome-terminal"}, "gnome-terminal -- ssh me@203.0.113.10"},
		{"", []string{"konsole", "xterm"}, "konsole -e ssh me@203.0.113.10"},
		{"", []string{"xfce4-terminal"}, "xfce4-terminal -x ssh me@203.0.113.10"},
		{"kitty", []string{"kitty", "xterm"}, "kitty ssh me@203.0.113.10"},
		{"gone", []string{"xterm"}, "xterm -e ssh me@203.0.113.10"},
	} {
		got, err := terminal("T", ssh, c.preferred, only(c.have...))
		if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("%v: %v %v, want %s", c.have, got, err, c.want)
		}
	}
	if _, err := terminal("T", ssh, "", only()); err == nil {
		t.Error("no terminal at all should be an error")
	}
	if strings.Join(ssh, " ") != "ssh me@203.0.113.10" {
		t.Error("argv was changed")
	}
}
