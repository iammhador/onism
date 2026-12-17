// Command onism-docs turns docs/manual and the other guides into the
// documentation website. It is a module of its own: the app doesn't need it.
//
//	go run . <repository> <output folder>
//
// The order of the pages is in docs/manual/nav.txt. A link, a heading or a
// picture that doesn't exist stops the build.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"image"
	_ "image/png"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const source = "https://github.com/iammhador/onism"

var (
	//go:embed page.html
	pageHTML string
	//go:embed docs.css
	docsCSS []byte
	//go:embed docs.js
	docsJS []byte
)

type heading struct {
	Level    int
	ID, Text string
}

type page struct {
	File  string // from the top of the repository
	Out   string
	Menu  string
	Title string
	Desc  string
	Body  template.HTML
	Heads []heading
	ids   map[string]bool
	doc   ast.Node
	src   []byte
}

type group struct {
	Name  string
	Pages []*page
}

// part is one searchable piece: a heading and the text under it.
type part struct {
	Page string `json:"p"`
	URL  string `json:"u"`
	Head string `json:"h"`
	Text string `json:"t"`
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: onism-docs <repository> <output folder>")
		os.Exit(2)
	}
	if err := build(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "docs:", err)
		os.Exit(1)
	}
}

func build(repo, out string) error {
	groups, pages, err := readNav(repo)
	if err != nil {
		return err
	}
	md := goldmark.New(
		goldmark.WithExtensions(extension.Table, extension.TaskList),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(&look{}, 100))),
	)
	byFile := map[string]*page{}
	for _, p := range pages {
		if p.src, err = os.ReadFile(filepath.Join(repo, p.File)); err != nil {
			return err
		}
		p.doc = md.Parser().Parse(text.NewReader(p.src))
		p.outline()
		if p.Title == "" {
			return fmt.Errorf("%s has no title", p.File)
		}
		byFile[p.File] = p
	}

	var wrong []string
	var index []part
	if err := os.MkdirAll(filepath.Join(out, "img"), 0o755); err != nil {
		return err
	}
	for i, p := range pages {
		if i > 0 { // the overview only points to the others
			index = append(index, p.parts()...)
		}
		wrong = append(wrong, p.links(repo, out, byFile)...)
		var b bytes.Buffer
		if err := md.Renderer().Render(&b, p.src, p.doc); err != nil {
			return err
		}
		p.Body = template.HTML(strings.NewReplacer("<table>", `<div class="table"><table>`, "</table>", "</table></div>").Replace(b.String()))
	}
	if len(wrong) > 0 {
		return fmt.Errorf("these don't exist:\n  %s", strings.Join(wrong, "\n  "))
	}

	tpl, err := template.New("page").Parse(pageHTML)
	if err != nil {
		return err
	}
	for i, p := range pages {
		d := map[string]any{"P": p, "Groups": groups, "Source": source, "Home": i == 0}
		if i > 0 {
			d["Prev"] = pages[i-1]
		}
		if i+1 < len(pages) {
			d["Next"] = pages[i+1]
		}
		var b bytes.Buffer
		if err := tpl.Execute(&b, d); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, p.Out), b.Bytes(), 0o644); err != nil {
			return err
		}
	}
	js, err := json.Marshal(index)
	if err != nil {
		return err
	}
	for name, b := range map[string][]byte{"search.json": js, "docs.css": docsCSS, "docs.js": docsJS} {
		if err := os.WriteFile(filepath.Join(out, name), b, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("%s ready: %d pages, %d searchable parts\n", out, len(pages), len(index))
	return nil
}

func readNav(repo string) (groups []group, pages []*page, err error) {
	const dir = "docs/manual"
	b, err := os.ReadFile(filepath.Join(repo, dir, "nav.txt"))
	if err != nil {
		return nil, nil, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if name, ok := strings.CutPrefix(line, "# "); ok {
			groups = append(groups, group{Name: name})
			continue
		}
		file, menu, ok := strings.Cut(line, "|")
		if !ok || len(groups) == 0 {
			return nil, nil, fmt.Errorf("nav.txt: can't read %q", line)
		}
		file = path.Join(dir, strings.TrimSpace(file))
		base := strings.ToLower(strings.TrimSuffix(path.Base(file), ".md"))
		p := &page{File: file, Out: base + ".html", Menu: strings.TrimSpace(menu)}
		g := &groups[len(groups)-1]
		g.Pages = append(g.Pages, p)
		pages = append(pages, p)
	}
	return groups, pages, nil
}

// outline takes the title out of the text and lists the headings.
func (p *page) outline() {
	p.ids = map[string]bool{}
	var title ast.Node
	for n := p.doc.FirstChild(); n != nil; n = n.NextSibling() {
		switch n := n.(type) {
		case *ast.Heading:
			id, _ := n.AttributeString("id")
			h := heading{n.Level, string(id.([]byte)), plain(n, p.src)}
			p.ids[h.ID] = true
			if n.Level == 1 && title == nil {
				title, p.Title = n, h.Text
			} else {
				p.Heads = append(p.Heads, h)
			}
		case *ast.Paragraph:
			if p.Desc == "" {
				p.Desc = strings.TrimSpace(plain(n, p.src))
			}
		}
	}
	if title != nil {
		p.doc.RemoveChild(p.doc, title)
	}
}

func (p *page) parts() []part {
	cur := part{Page: p.Menu, URL: p.Out}
	var all []part
	for n := p.doc.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok {
			if cur.Text != "" {
				all = append(all, cur)
			}
			id, _ := h.AttributeString("id")
			cur = part{Page: p.Menu, URL: p.Out + "#" + string(id.([]byte)), Head: plain(h, p.src)}
			continue
		}
		cur.Text = strings.TrimSpace(cur.Text + " " + plain(n, p.src))
	}
	return append(all, cur)
}

var outside = regexp.MustCompile(`^[a-z]+:`)

// links points links to the pages of the site, or to GitHub for a file that
// is no page, and copies the pictures. It returns what doesn't exist.
func (p *page) links(repo, out string, byFile map[string]*page) (wrong []string) {
	resolve := func(dest []byte) []byte {
		s := string(dest)
		if outside.MatchString(s) {
			return dest
		}
		file, anchor, hasAnchor := strings.Cut(s, "#")
		to := p
		if file != "" {
			full := path.Join(path.Dir(p.File), file)
			if to = byFile[full]; to == nil {
				if _, err := os.Stat(filepath.Join(repo, full)); err != nil || strings.HasPrefix(full, "..") {
					wrong = append(wrong, p.File+": "+s)
				}
				return []byte(source + "/blob/master/" + full + s[len(file):])
			}
		}
		if !hasAnchor {
			return []byte(to.Out)
		}
		if !to.ids[anchor] {
			wrong = append(wrong, p.File+": "+s)
		}
		return []byte(to.Out + "#" + anchor)
	}
	_ = ast.Walk(p.doc, func(n ast.Node, in bool) (ast.WalkStatus, error) {
		if !in {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link:
			n.Destination = resolve(n.Destination)
		case *ast.Image:
			src := filepath.Join(repo, path.Dir(p.File), string(n.Destination))
			b, err := os.ReadFile(src)
			if err != nil {
				wrong = append(wrong, p.File+": "+string(n.Destination))
				return ast.WalkContinue, nil
			}
			if c, err := size(b); err == nil {
				if c.Height > c.Width {
					n.SetAttributeString("tall", true)
				}
				n.SetAttributeString("width", []byte(fmt.Sprint(c.Width)))
				n.SetAttributeString("height", []byte(fmt.Sprint(c.Height)))
			}
			name := "img/" + filepath.Base(src)
			if err := os.WriteFile(filepath.Join(out, name), b, 0o644); err != nil {
				wrong = append(wrong, err.Error())
			}
			n.Destination = []byte(name)
		}
		return ast.WalkContinue, nil
	})
	return wrong
}

// size reads the width and height of a WebP or PNG picture, so that the page
// doesn't jump while it loads.
func size(b []byte) (image.Config, error) {
	if len(b) > 30 && string(b[8:12]) == "WEBP" {
		le := func(i, n int) (v int) {
			for k := n - 1; k >= 0; k-- {
				v = v<<8 | int(b[i+k])
			}
			return v
		}
		switch string(b[12:16]) {
		case "VP8 ":
			return image.Config{Width: le(26, 2) & 0x3fff, Height: le(28, 2) & 0x3fff}, nil
		case "VP8L":
			v := le(21, 4)
			return image.Config{Width: v&0x3fff + 1, Height: v>>14&0x3fff + 1}, nil
		case "VP8X":
			return image.Config{Width: le(24, 3) + 1, Height: le(27, 3) + 1}, nil
		}
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	return c, err
}

// plain is the text of a node without its marks.
func plain(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, in bool) (ast.WalkStatus, error) {
		if !in {
			if c.Type() == ast.TypeBlock {
				b.WriteByte(' ')
			}
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *ast.Image:
			return ast.WalkSkipChildren, nil
		case *ast.AutoLink:
			b.Write(c.URL(src))
		case *ast.Text:
			b.Write(c.Segment.Value(src))
			if c.SoftLineBreak() || c.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(c.Value)
		case *ast.CodeBlock, *ast.FencedCodeBlock:
			for i := 0; i < c.Lines().Len(); i++ {
				l := c.Lines().At(i)
				b.Write(l.Value(src))
			}
		}
		return ast.WalkContinue, nil
	})
	return strings.Join(strings.Fields(b.String()), " ")
}

// look draws headings with a link to themselves, tables that scroll on a
// phone, and code with a copy button.
type look struct{}

func (l *look) RegisterFuncs(r renderer.NodeRendererFuncRegisterer) {
	r.Register(ast.KindHeading, l.heading)
	r.Register(ast.KindFencedCodeBlock, l.code)
	r.Register(ast.KindImage, l.image)
}

func (l *look) heading(w util.BufWriter, src []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
	h := n.(*ast.Heading)
	id, _ := h.AttributeString("id")
	if in {
		fmt.Fprintf(w, "<h%d id=\"%s\">", h.Level, id)
	} else {
		fmt.Fprintf(w, "<a class=\"self\" href=\"#%s\" aria-label=\"Link to this part\">#</a></h%d>\n", id, h.Level)
	}
	return ast.WalkContinue, nil
}

func (l *look) code(w util.BufWriter, src []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
	if !in {
		return ast.WalkContinue, nil
	}
	_, _ = w.WriteString("<div class=\"code\"><pre tabindex=\"0\"><code>")
	for i := 0; i < n.Lines().Len(); i++ {
		line := n.Lines().At(i)
		_, _ = w.Write(util.EscapeHTML(line.Value(src)))
	}
	_, _ = w.WriteString("</code></pre><button type=\"button\" class=\"copy\">Copy</button></div>\n")
	return ast.WalkSkipChildren, nil
}

func (l *look) image(w util.BufWriter, src []byte, n ast.Node, in bool) (ast.WalkStatus, error) {
	if !in {
		return ast.WalkContinue, nil
	}
	m := n.(*ast.Image)
	width, _ := m.AttributeString("width")
	height, _ := m.AttributeString("height")
	class := "shot"
	if _, tall := m.AttributeString("tall"); tall {
		class = "shot tall"
	}
	fmt.Fprintf(w, "<a class=\"%s\" href=\"%s\"><img src=\"%s\" alt=\"%s\" width=\"%s\" height=\"%s\" loading=\"lazy\"></a>",
		class, m.Destination, m.Destination, util.EscapeHTML([]byte(altText(m, src))), width, height)
	return ast.WalkSkipChildren, nil
}

func altText(m *ast.Image, src []byte) string {
	var b strings.Builder
	for c := m.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			b.Write(t.Segment.Value(src))
		}
	}
	return b.String()
}
