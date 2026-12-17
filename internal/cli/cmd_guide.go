package cli

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/term"

	"vault/internal/serve"
)

// guideText is docs/GUIDE.md, embedded through the web app (it is also the
// app's Help page).
func guideText() string {
	b, err := fs.ReadFile(serve.Web(), "guide.md")
	if err != nil {
		return "the guide is missing from this build: see docs/GUIDE.md\n"
	}
	return string(b)
}

// cmdGuide shows the guide, in a pager when there is a terminal.
func (a *App) cmdGuide(args []string) error {
	text := guideText()
	if a.out != os.Stdout || !term.IsTerminal(int(os.Stdout.Fd())) {
		_, err := fmt.Fprint(a.out, text)
		return err
	}
	pager := os.Getenv("PAGER")
	if pager == "" {
		pager = "less"
	}
	if _, err := exec.LookPath(strings.Fields(pager)[0]); err != nil {
		_, err := fmt.Fprint(a.out, text)
		return err
	}
	cmd := exec.Command("sh", "-c", pager)
	if strings.HasPrefix(pager, "less") {
		cmd.Env = append(os.Environ(), "LESS=FRX")
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(text), os.Stdout, os.Stderr
	return cmd.Run()
}

// cmdPlaces lists where things can go, most recently used first.
func (a *App) cmdPlaces(args []string) error {
	fs, err := parseFlags(args, []string{"json", "menu"}, nil, nil)
	if err != nil {
		return err
	}
	ps, err := a.places()
	if err != nil {
		return err
	}
	if fs.b["json"] {
		return a.writeJSON(map[string]any{"places": ps, "default": a.Cfg.Default})
	}
	def := a.Cfg.Default
	if t, ok := a.Cfg.Alias[def]; ok {
		def = t
	}
	for _, p := range ps {
		path, short := p["path"].(string), p["short"].(string)
		n := p["count"].(int)
		sub := path
		if n > 0 {
			sub += fmt.Sprintf(" · %d item", n)
			if n != 1 {
				sub += "s"
			}
		}
		if path == def {
			sub += " · default"
		}
		if fs.b["menu"] {
			glyph := "\U000f024b" // folder
			if p["project"].(bool) {
				glyph = "\U000f0770" // folder-open
			}
			fmt.Fprintf(a.out, "%s\t@%s\t%s\n", glyph, short, sub)
		} else {
			fmt.Fprintf(a.out, "@%-18s %s\n", short, sub)
		}
	}
	return nil
}

// cmdTags lists tags, most used first.
func (a *App) cmdTags(args []string) error {
	fs, err := parseFlags(args, []string{"json", "menu"}, nil, nil)
	if err != nil {
		return err
	}
	vs, err := a.liveViews()
	if err != nil {
		return err
	}
	f := a.facets(vs)
	if fs.b["json"] {
		return a.writeJSON(map[string]any{"tags": f["tags"]})
	}
	b, _ := json.Marshal(f["tags"])
	var tags []struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	_ = json.Unmarshal(b, &tags)
	for _, t := range tags {
		if fs.b["menu"] {
			fmt.Fprintf(a.out, "\U000f04f9\t#%s\t%d\n", t.Name, t.Count)
		} else {
			fmt.Fprintf(a.out, "#%-20s %d\n", t.Name, t.Count)
		}
	}
	return nil
}
