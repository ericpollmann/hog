package main

import (
	"bufio"
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

type printer struct {
	w     *bufio.Writer
	n     int
	mode  string
	color bool
}

func printMain(n int, app, mode, view string, color bool) {
	root := printRoot(app, mode, view)
	p := &printer{w: bufio.NewWriter(os.Stdout), n: n, mode: mode, color: color}
	defer p.w.Flush()
	if reduced {
		p.line("%s", rootHint())
	}
	switch name := strings.ToLower(app); {
	case name == "macos" || name == "kernel":
		p.kernel(childNamed(root, "macos"), root.Info)
	case app != "" && view == "tree":
		p.tree(childNamed(root, name))
	case app != "":
		p.processes(childNamed(root, name), strings.Contains(app, "Chrome"))
	default:
		p.overview(root, view)
	}
}

func printRoot(app, mode, view string) *Node {
	claude := func() map[int]string { return nil }
	if app != "" {
		claude = async(claudeRoles)
	}
	roles := func(sc *scanned) map[int]string {
		if app == "" {
			return nil
		}
		return rolesFrom(sc, claude())
	}
	m := modeNamed(mode)
	if m == nil {
		sc := collect(app != "")
		return memTrees(sc, roles(sc), view)[view]
	}
	s := &Sampler{}
	s.push(collect(false))
	time.Sleep(time.Second)
	sc := collect(app != "")
	s.roles = roles(sc)
	return s.sample(sc, m)[view]
}

func childNamed(p *Node, lower string) *Node {
	if i := slices.IndexFunc(p.Children, func(c *Node) bool { return strings.ToLower(c.Name) == lower }); i >= 0 {
		return p.Children[i]
	}
	return &Node{}
}

func printWidth() int {
	if c := atoi(os.Getenv("COLUMNS")); c > 0 {
		return c
	}
	if ws, err := unix.IoctlGetWinsize(1, unix.TIOCGWINSZ); err == nil && ws.Col > 0 {
		return int(ws.Col)
	}
	return 80
}

func (p *printer) line(format string, a ...any) { fmt.Fprintf(p.w, format+"\n", a...) }

func (p *printer) size(v float64) string { return fmtSize(v, p.mode) }

func (p *printer) head(nodes []*Node) []*Node { return nodes[:min(p.n, len(nodes))] }

func (p *printer) paint(color int, text string) string {
	if !p.color {
		return text
	}
	return fmt.Sprintf("\033[38;5;%dm%s\033[0m", color, text)
}

func (p *printer) kernel(mac *Node, info *Info) {
	if p.mode != "mem" {
		p.line("%s  %s", sizeText(mac, p.mode), mac.Label)
		return
	}
	p.line("Wired %.1f GB of %.1f GB RAM (%.1f GB set aside at boot)", mac.Size/1048576, info.Total/1048576, info.Boot/1048576)
	p.line("\nKernel subsystems and drivers")
	p.labelled(mac.Children)
	p.line("\nZones")
	p.labelled(childNamed(mac, "zones").Children)
}

func (p *printer) labelled(nodes []*Node) {
	for _, c := range p.head(nodes) {
		p.line("%s  %-40s %s", p.size(c.Size), c.Name, c.Label)
	}
}

func (p *printer) tree(n *Node) {
	if n.Name == "" {
		p.line("")
		return
	}
	p.subtree(n, 0)
}

func (p *printer) subtree(n *Node, depth int) {
	text := p.size(n.Size) + "  " + strings.Repeat("  ", depth) + n.title()
	if n.hasPid() {
		text += fmt.Sprintf("  pid %d", n.Pid)
	}
	if l := rowLabel(n, p.mode); l != "" {
		text += "  " + l
	}
	p.line("%s", text)
	for _, c := range p.head(n.Children) {
		p.subtree(c, depth+1)
	}
	if rest := n.Children[min(p.n, len(n.Children)):]; len(rest) > 0 {
		p.line("%s  %s%d more", p.size(sumSize(rest)), strings.Repeat("  ", depth+1), len(rest))
	}
}

func (p *printer) processes(program *Node, chrome bool) {
	nodes := mapf(slices.Collect(maps.Values(pidTrails(program))), lastOf)
	if program.hasPid() && program.Name != "" {
		nodes = append(nodes, program)
	}
	slices.SortStableFunc(nodes, func(a, b *Node) int { return cmp.Or(cmp.Compare(b.Size, a.Size), cmp.Compare(a.Pid, b.Pid)) })
	labelled := false
	for _, n := range nodes {
		fields := []string{p.size(n.Size), fmt.Sprintf("%6d", n.Pid), n.Name, n.Label, n.Where}
		p.line("%s", strings.Join(slices.DeleteFunc(fields, func(x string) bool { return x == "" }), "  "))
		labelled = labelled || n.Label != ""
	}
	if labelled && chrome {
		p.line("\n%s", chromeHint)
	}
}

func (p *printer) overview(root *Node, view string) {
	texts := viewTexts[view]
	switch m := modeNamed(p.mode); p.mode {
	case "cpu":
		p.line("CPU %s, %d cores (%d%% capacity)", texts[0], int(root.Info.Total)/100, int(root.Info.Total))
	case "mem":
		p.line("Memory %s, %.1f GB RAM", texts[0], root.Info.Total/1048576)
	default:
		p.line("%s%s %s, %s total", strings.ToUpper(m.title[:1]), m.title[1:], texts[0], strings.TrimSpace(p.size(root.Info.Total-root.Info.Idle)))
	}
	colors := Colors{}
	parts, total, legend := viewBarParts(root, root.Children, colors, true, p.n, "▓ other "+texts[1])
	for _, c := range p.head(root.Children) {
		p.program(c, colors)
	}
	if others := root.Children[min(p.n, len(root.Children)):]; len(others) > 0 {
		p.line("%s  %s", p.size(sumSize(others)), p.paint(otherColor, fmt.Sprintf("%d other %s", len(others), texts[1])))
	}
	var bar strings.Builder
	for i, width := range barSegments(parts, total, printWidth()) {
		if width > 0 {
			bar.WriteString(p.paint(parts[i].color, strings.Repeat(parts[i].text, width)))
		}
	}
	p.line("\n%s\n%s", bar.String(), strings.Join(mapf(legend, func(l part) string { return p.paint(l.color, l.text) }), "  "))
}

func (p *printer) program(c *Node, colors Colors) {
	label := ""
	if c.Unknown {
		label = "  " + c.Label
	} else if l := rowLabel(c, p.mode); c.HasSelf && l != "" {
		label = "  " + l
	}
	p.line("%s  %s%s", sizeText(c, p.mode), p.paint(colors.get(true, c.Name, 0), c.title()), label)
	if len(c.Children) < 2 {
		return
	}
	for _, k := range c.Children[:2] {
		detail := ""
		if c.Kind == "macos" {
			detail = "  " + k.Label
		}
		p.line("  %s  %s%s", p.size(k.Size), k.title(), detail)
	}
	if len(c.Children) > 2 {
		p.line("  %s  more (run hog \"%s\" to expand)", p.size(c.Size-c.Children[0].Size-c.Children[1].Size), c.Name)
	}
}
