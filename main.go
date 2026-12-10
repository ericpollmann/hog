package main

import (
	"bufio"
	"cmp"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	chromeHint     = "Tab names per process: Chrome menu Window > Task Manager (right-click a column header to add Process ID)"
	claudeHint     = "● busy  ○ idle  ◆ waiting for you   ctx: context size now   out: output tokens so far"
	memInterval    = 2 * time.Second
	sampleInterval = 200 * time.Millisecond
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--collect" {
		collectorMain()
		return
	}
	setupCollector()
	n, app, mode, forcePrint, view := 10, "", "mem", false, "program"
	for _, a := range os.Args[1:] {
		switch {
		case a == "--selftest":
			selftest()
			return
		case strings.HasPrefix(a, "--") && modeNamed(a[2:]) != nil:
			mode = a[2:]
		case a == "--tree":
			view = "tree"
		case a == "--print":
			forcePrint = true
		case isDigits(a):
			n = atoi(a)
		default:
			app = a
		}
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		sig := <-sigs
		restoreTerminal()
		if sig == syscall.SIGINT {
			os.Exit(0)
		}
		os.Exit(128 + int(sig.(syscall.Signal)))
	}()
	_, err := unix.IoctlGetTermios(1, unix.TIOCGETA)
	if tty := err == nil; forcePrint || app != "" || !tty {
		printMain(n, app, mode, view, tty && os.Getenv("NO_COLOR") == "")
	} else {
		interactive(mode, view)
	}
}

func printMain(n int, app, mode, view string, color bool) {
	var root *Node
	claude := func() map[int]string { return nil }
	if app != "" {
		claude = async(claudeRoles)
	}
	if m := modeNamed(mode); m != nil {
		s := &Sampler{}
		s.push(collect(false))
		time.Sleep(time.Second)
		sc := collect(app != "")
		if app != "" {
			s.roles = rolesFrom(sc, claude())
		}
		root = s.sample(sc, m)[view]
	} else {
		sc, roles := collect(app != ""), map[int]string{}
		if app != "" {
			roles = rolesFrom(sc, claude())
		}
		root = memTrees(sc, roles, view)[view]
	}
	cols := 80
	if ws, err := unix.IoctlGetWinsize(1, unix.TIOCGWINSZ); err == nil && ws.Col > 0 {
		cols = int(ws.Col)
	}
	if c := atoi(os.Getenv("COLUMNS")); c > 0 {
		cols = c
	}
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()
	sz := func(v float64) string { return fmtSize(v, mode) }
	out := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }
	head := func(nodes []*Node) []*Node { return nodes[:min(n, len(nodes))] }
	paint := func(c int, t string) string {
		if color {
			return fmt.Sprintf("\033[38;5;%dm%s\033[0m", c, t)
		}
		return t
	}
	childNamed := func(p *Node, name string) *Node {
		if i := slices.IndexFunc(p.Children, func(c *Node) bool { return strings.ToLower(c.Name) == name }); i >= 0 {
			return p.Children[i]
		}
		return &Node{}
	}
	if reduced {
		out("%s", rootHint())
	}
	lower := strings.ToLower(app)
	switch {
	case lower == "macos" || lower == "kernel":
		mac := childNamed(root, "macos")
		if mode != "mem" {
			out("%s  %s", sizeText(mac, mode), mac.Label)
			break
		}
		out("Wired %.1f GB of %.1f GB RAM (%.1f GB set aside at boot)", mac.Size/1048576, root.Info.Total/1048576, root.Info.Boot/1048576)
		for i, rows := range [][]*Node{mac.Children, childNamed(mac, "zones").Children} {
			out("\n%s", []string{"Kernel subsystems and drivers", "Zones"}[i])
			for _, c := range head(rows) {
				out("%s  %-40s %s", sz(c.Size), c.Name, c.Label)
			}
		}
	case app != "" && view == "tree":
		var show func(*Node, int)
		show = func(nd *Node, depth int) {
			line := sz(nd.Size) + "  " + strings.Repeat("  ", depth) + nd.title()
			if nd.hasPid() {
				line += fmt.Sprintf("  pid %d", nd.Pid)
			}
			if l := rowLabel(nd, mode); l != "" {
				line += "  " + l
			}
			out("%s", line)
			for _, c := range head(nd.Children) {
				show(c, depth+1)
			}
			if rest := nd.Children[min(n, len(nd.Children)):]; len(rest) > 0 {
				out("%s  %s%d more", sz(sumSize(rest)), strings.Repeat("  ", depth+1), len(rest))
			}
		}
		if tree := childNamed(root, lower); tree.Name != "" {
			show(tree, 0)
		} else {
			out("")
		}
	case app != "":
		procs := slices.Collect(maps.Values(pidTrails(childNamed(root, lower))))
		nodes := mapf(procs, lastOf)
		if tree := childNamed(root, lower); tree.hasPid() && tree.Name != "" {
			nodes = append(nodes, tree)
		}
		slices.SortStableFunc(nodes, func(a, b *Node) int { return cmp.Or(cmp.Compare(b.Size, a.Size), cmp.Compare(a.Pid, b.Pid)) })
		labelled := false
		for _, p := range nodes {
			fields := []string{sz(p.Size), fmt.Sprintf("%6d", p.Pid), p.Name, p.Label, p.Where}
			out("%s", strings.Join(slices.DeleteFunc(fields, func(x string) bool { return x == "" }), "  "))
			labelled = labelled || p.Label != ""
		}
		if labelled && strings.Contains(app, "Chrome") {
			out("\n%s", chromeHint)
		}
	default:
		switch m := modeNamed(mode); mode {
		case "cpu":
			out("CPU %s, %d cores (%d%% capacity)", viewTexts[view][0], int(root.Info.Total)/100, int(root.Info.Total))
		case "mem":
			out("Memory %s, %.1f GB RAM", viewTexts[view][0], root.Info.Total/1048576)
		default:
			out("%s%s %s, %s total", strings.ToUpper(m.title[:1]), m.title[1:], viewTexts[view][0], strings.TrimSpace(sz(root.Info.Total-root.Info.Idle)))
		}
		colors := Colors{}
		parts, total, legend := viewBarParts(root, root.Children, colors, true, n, "▓ other "+viewTexts[view][1])
		for _, c := range head(root.Children) {
			label := ""
			if c.Unknown {
				label = "  " + c.Label
			} else if l := rowLabel(c, mode); c.HasSelf && l != "" {
				label = "  " + l
			}
			out("%s  %s%s", sizeText(c, mode), paint(colors.get(true, c.Name, 0), c.title()), label)
			if len(c.Children) > 1 {
				for _, k := range c.Children[:2] {
					d := ""
					if c.Kind == "macos" {
						d = "  " + k.Label
					}
					out("  %s  %s%s", sz(k.Size), k.title(), d)
				}
			}
			if len(c.Children) > 2 {
				out("  %s  more (run hog \"%s\" to expand)", sz(c.Size-c.Children[0].Size-c.Children[1].Size), c.Name)
			}
		}
		if others := root.Children[min(n, len(root.Children)):]; len(others) > 0 {
			out("%s  %s", sz(sumSize(others)), paint(otherColor, fmt.Sprintf("%d other %s", len(others), viewTexts[view][1])))
		}
		var bar strings.Builder
		for i, sw := range barSegments(parts, total, cols) {
			if sw > 0 {
				bar.WriteString(paint(parts[i].color, strings.Repeat(parts[i].text, sw)))
			}
		}
		out("\n%s\n%s", bar.String(), strings.Join(mapf(legend, func(l part) string { return paint(l.color, l.text) }), "  "))
	}
}
