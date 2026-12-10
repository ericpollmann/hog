package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

var modeKeys = map[int]string{'m': "mem", 'c': "cpu", 'd': "disk", 'e': "energy", 'g': "gpu"}

type Collector struct {
	mu              sync.Mutex
	mode            string
	paused, stopped bool
	wake, updated   chan struct{}
	roots           map[string]map[string]*Node
	version         int
	sampler         *Sampler
}

func (c *Collector) wakeUp() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *Collector) state() (string, bool, bool, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mode, c.paused, c.stopped, c.version
}

func (c *Collector) update(f func()) {
	c.mu.Lock()
	f()
	c.mu.Unlock()
	select {
	case c.updated <- struct{}{}:
	default:
	}
}

func (c *Collector) run() {
	var nextRoles time.Time
	roles := make(chan map[int]string, 1)
	tick := time.NewTicker(sampleInterval)
	defer tick.Stop()
	for {
		mode, paused, stopped, _ := c.state()
		if stopped {
			return
		}
		select {
		case r := <-roles:
			c.sampler.roles = r
		default:
		}
		if now := time.Now(); !paused {
			if !now.Before(nextRoles) {
				nextRoles = now.Add(memInterval)
				go func() { roles <- processRoles() }()
			}
			sc := collect(false)
			if r := c.sampler.sample(sc, modeNamed(mode)); r != nil {
				c.update(func() { c.roots[mode], c.version = r, c.version+1 })
			}
			if mode == "mem" || c.roots["mem"] == nil {
				m := memTrees(sc, c.sampler.roles, "program", "tree")
				c.update(func() { c.roots["mem"], c.version = m, c.version+1 })
			}
		}
		select {
		case <-c.wake:
		case <-tick.C:
		}
	}
}

func (c *Collector) root(view string) *Node {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.roots[c.mode][view]
}

type App struct {
	t           *terminal
	col         *Collector
	nav         *Nav
	colors      Colors
	status      string
	seenVersion int
	view        string
	sync        bool
}

func rowName(n *Node, depth int) string {
	pid, name := strings.Repeat(" ", 6), n.title()
	if n.hasPid() {
		pid, name = fmt.Sprintf("%6d", n.Pid), n.Name
	}
	return pid + "  " + strings.Repeat("  ", depth) + name
}

func leaves(n *Node) []*Node {
	if n.hasPid() {
		return []*Node{n}
	}
	var out []*Node
	for _, c := range n.Children {
		out = append(out, leaves(c)...)
	}
	return out
}

func (a *App) refreshData() bool {
	_, _, _, v := a.col.state()
	root := a.col.root(a.view)
	if v == a.seenVersion || root == nil {
		return false
	}
	a.seenVersion = v
	if a.nav == nil {
		a.nav = newNav(root)
		return true
	}
	a.nav.setRoot(root)
	if a.sync {
		a.nav.gone = ""
		a.nav.syncCursor()
		a.sync = false
	}
	return true
}

func (a *App) draw() {
	t, nav := a.t, a.nav
	t.erase()
	h, w := t.h, t.w
	mode, paused, _, _ := a.col.state()
	if nav == nil {
		title := "memory"
		if m := modeNamed(mode); m != nil {
			title = m.title
		}
		t.put(0, 0, "hog: collecting "+title+" data...", 0)
		return
	}
	chain, info := nav.chain(), nav.root.Info
	right := []string{viewTexts[info.View][0]}
	if nav.filter != "" {
		right = append(right, "filter: "+nav.filter)
	}
	if paused {
		right = append(right, "PAUSED")
	}
	switch info.Mode {
	case "mem":
		right = append(right, fmt.Sprintf("%.1f GB RAM", info.Total/1048576))
	case "cpu":
		right = append(right, fmt.Sprintf("%d cores", int(info.Total)/100))
	default:
		right = append(right, strings.TrimSpace(fmtSize(info.Total-info.Idle, info.Mode))+" total")
	}
	listTop := 5
	if reduced {
		t.put(4, 0, rootHint(), aDim)
		listTop++
	}
	crumbText, rtxt := crumbs(chain), strings.Join(right, "  ")
	t.put(0, 0, crumbText, aBold)
	t.put(0, max(w-runeLen(rtxt)-1, runeLen(crumbText)+2), rtxt, aDim)
	nav.height = max(h-4-listTop, 1)
	cur, ft := lastOf(chain), nav.focusedTrail()
	if nav.gone != "" {
		a.status, nav.gone = nav.gone+" is gone.", ""
	}
	rows, fi := nav.rows(), nav.focusRow()
	atRoot, listH := len(nav.path) == 0, nav.height
	nav.show(nav.cursor)
	indexOf := map[*Node]int{}
	for i, k := range cur.Children {
		indexOf[k] = i
	}
	nameW := 10
	for _, r := range rows {
		nameW = max(nameW, runeLen(rowName(lastOf(r), len(r)-1)))
	}
	nameW = min(nameW, max(w/2, 20))
	drawRow := func(y int, tr []*Node, mark string, markAttr, at attr) {
		node, hue, more := lastOf(tr), otherColor, " "
		if i := indexOf[tr[0]]; i < maxSegments {
			hue = a.colors.get(atRoot, tr[0].Name, i)
		}
		if len(node.Children) > 0 {
			more = map[bool]string{false: "▸", true: "▾"}[nav.expanded(tr)]
		}
		st := sizeText(node, info.Mode)
		x := runeLen(st) + 2
		t.put(y, 0, mark, markAttr)
		t.put(y, 1, st+" ", at)
		t.put(y, x, more+" ", at)
		name := rowName(node, len(tr)-1)
		t.put(y, x+2, cut(name+strings.Repeat(" ", max(nameW-runeLen(name), 0)), nameW), t.pair(hue)|at|aBold)
		lx, where := x+3+nameW, node.Where
		room := w - 1 - lx - runeLen(where) - 2
		if where == "" || room < 20 {
			where, room = "", w-1-lx
		}
		t.put(y, lx, cut(rowLabel(node, info.Mode), room), at)
		if where != "" {
			t.put(y, w-1-runeLen(where), where, at|aDim)
		}
	}
	for row := nav.top; row < min(nav.top+listH, len(rows)); row++ {
		mark, markAttr, at := " ", attr(0), attr(0)
		if row == fi {
			markAttr, at = aReverse, aReverse
		}
		if row == nav.cursor {
			mark = ">"
			if row != fi {
				markAttr = aDim
			}
		}
		drawRow(listTop+row-nav.top, rows[row], mark, markAttr, at)
	}
	switch {
	case fi >= 0 && fi < nav.top:
		drawRow(listTop-1, rows[fi], "↑", aReverse, aReverse)
	case fi >= nav.top+listH:
		drawRow(listTop+listH, rows[fi], "↓", aReverse, aReverse)
	}
	if len(rows) == 0 {
		t.put(listTop, 2, map[bool]string{true: "(nothing matches filter)", false: "(empty)"}[nav.filter != ""], 0)
	}
	if len(chain) > 1 && strings.Contains(chain[1].Name, "Chrome") && slices.ContainsFunc(leaves(cur), func(k *Node) bool { return k.Label != "" }) {
		t.put(h-3, 0, chromeHint, aDim)
	} else if slices.ContainsFunc(rows, func(r []*Node) bool { return lastOf(r).Name == "claude" && lastOf(r).Label != "" }) {
		t.put(h-3, 0, claudeHint, aDim)
	}
	t.put(h-2, 0, a.status, aBold)
	parts, total, legend := viewBarParts(cur, cur.Children, a.colors, atRoot, maxSegments, "")
	seg := -1
	if ft != nil {
		if i, ok := indexOf[ft[0]]; ok {
			seg = i
		}
	}
	x := 0
	for si, sw := range barSegments(parts, total, w-1) {
		if s := parts[si]; sw > 0 {
			t.put(1, x, strings.Repeat(s.text, sw), t.pair(s.color))
			if (seg < maxSegments && si == seg) || (seg >= maxSegments && s.text == "▓") {
				t.put(2, x, strings.Repeat("━", sw), aBold)
			}
		} else if seg == si {
			t.put(2, max(x-1, 0), "━", aBold)
		}
		x += sw
	}
	x = 0
	for _, l := range legend {
		t.put(3, x, l.text, t.pair(l.color))
		x += runeLen(l.text) + 2
	}
	t.put(h-1, 0, hint, aDim)
}

func (a *App) kill(sig unix.Signal) {
	pids, what, refusal := a.nav.killTarget()
	if len(pids) == 0 {
		a.status = refusal
		return
	}
	signame := unix.SignalName(sig)
	a.status = fmt.Sprintf("Kill %s with %s? Enter confirms, any other key cancels.", what, signame)
	a.draw()
	target, k := a.nav.focus, -1
	for k == -1 {
		k = a.t.readKey(time.Second, a.col.updated)
		if k != -1 || !a.refreshData() {
			continue
		}
		if !a.nav.holds(target) {
			a.status = ""
			return
		}
		a.draw()
	}
	if k != keyEnter {
		a.status = "Kill cancelled."
		return
	}
	var errs groups[int]
	for _, p := range pids {
		if err := unix.Kill(p, sig); err != nil {
			s := strings.ToUpper(err.Error()[:1]) + err.Error()[1:]
			errs.add(s, p)
		}
	}
	failed := 0
	parts := mapf(errs.keys, func(e string) string {
		failed += len(errs.m[e])
		return fmt.Sprintf("%s (pid %s)", e, joinInts(errs.m[e][:min(5, len(errs.m[e]))], ","))
	})
	switch {
	case failed > 0:
		a.status = fmt.Sprintf("Sent %s to %d of %d; failed: %s", signame, len(pids)-failed, len(pids), strings.Join(parts, "; "))
	case len(pids) == 1:
		a.status = fmt.Sprintf("Sent %s to 1 pid.", signame)
	default:
		a.status = fmt.Sprintf("Sent %s to %d pids.", signame, len(pids))
	}
	a.col.wakeUp()
}

func detailsText(n *Node, pids []int) []string {
	if len(pids) == 0 {
		lines := []string{n.Name + "  " + n.Label}
		for _, c := range n.Children {
			lines = append(lines, "  "+c.Name+"  "+c.Label)
		}
		return lines
	}
	lines := splitLines(run(15*time.Second, "ps", "-o", "pid,ppid,user,%cpu,%mem,rss,vsz,etime,time,command", "-p", joinInts(pids[:min(200, len(pids))], ",")))
	if len(pids) == 1 {
		vm := splitLines(run(20*time.Second, "vmmap", "--summary", strconv.Itoa(pids[0])))
		if len(vm) == 0 {
			vm = []string{"vmmap gave no output (permission denied or process gone)"}
		}
		lines = append(append(lines, ""), vm...)
	}
	return lines
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func expandTabs(s string) string {
	var b []rune
	for _, r := range s {
		if r == '\t' {
			b = append(b, []rune(strings.Repeat(" ", 8-len(b)%8))...)
		} else {
			b = append(b, r)
		}
	}
	return string(b)
}

func (a *App) details() {
	f := a.nav.focused()
	if f == nil {
		return
	}
	name := strings.TrimSpace(rowName(f, 0))
	a.status = "Loading details for " + name + "..."
	a.draw()
	a.t.refresh()
	a.status = ""
	lines, top := detailsText(f, filteredPids(f, a.nav.filter)), 0
	for {
		a.t.erase()
		h := a.t.h
		a.t.put(0, 0, "Details: "+name+"   (Up/Down/PgUp/PgDn scroll, q or Esc closes)", aBold)
		for i, line := range lines[min(top, len(lines)):min(top+h-2, len(lines))] {
			a.t.put(1+i, 0, expandTabs(line), 0)
		}
		k := a.t.readKey(time.Second)
		if k == 'q' || k == keyEsc {
			return
		}
		top += map[int]int{keyDown: 1, keyUp: -1, keyNPage: h - 3, ' ': h - 3, keyPPage: 3 - h}[k]
		top = max(0, min(top, max(len(lines)-(h-2), 0)))
	}
}

func (a *App) filterPrompt() {
	for text := ""; ; {
		a.nav.setFilter(strings.ToLower(text))
		a.status = "Filter: " + text + "_   (Enter keeps, Esc clears)"
		a.draw()
		switch k := a.t.readKey(time.Second); {
		case k == keyEnter || k == keyEsc:
			if k == keyEsc {
				a.nav.setFilter("")
			}
			a.status = ""
			return
		case k == keyBackspace:
			text = cut(text, runeLen(text)-1)
		case k >= 32 && k < 127:
			text += string(rune(k))
		}
	}
}

func (a *App) loop() {
	for dirty := true; ; {
		if a.refreshData() || dirty {
			a.draw()
		}
		k := a.t.readKey(time.Second, a.col.updated)
		if dirty = k != -1; !dirty {
			continue
		}
		a.status = ""
		nav := a.nav
		switch {
		case k == 'q' || k == 'Q':
			return
		case k == ' ':
			a.col.update(func() { a.col.paused = !a.col.paused })
		case k == 't':
			a.view = map[string]string{"tree": "program", "program": "tree"}[a.view]
			if root := a.col.root(a.view); nav != nil && root != nil {
				nav.switchRoot(root)
			}
			a.seenVersion, a.sync = -1, true
		case nav != nil && (k == keyRight || k == keyEnter || k == keyLeft || k == keyBackspace):
			switch {
			case k == keyRight && nav.expand(), k == keyLeft && nav.collapse():
			case k == keyRight || k == keyEnter:
				nav.zoomIn(a.col.root("tree"))
			default:
				nav.zoomOut(a.col.root("program"))
			}
			if nav.view() != a.view {
				a.view, a.seenVersion = nav.view(), -1
			}
		case modeKeys[k] != "":
			a.col.update(func() { a.col.mode = modeKeys[k] })
			a.seenVersion, a.sync = -1, true
			a.col.wakeUp()
		case nav == nil:
		case k == keyDown || k == keyUp || k == keyNPage || k == keyPPage:
			nav.move(map[int]int{keyDown: 1, keyUp: -1, keyNPage: 10, keyPPage: -10}[k])
		case k == '-' || k == '+':
			nav.setAll(k == '+')
		case k == keyHome:
			nav.focusAt(0)
		case k == 'k' || k == 'K':
			a.kill(map[int]unix.Signal{'k': unix.SIGTERM, 'K': unix.SIGKILL}[k])
		case k == 'i':
			a.details()
		case k == '/':
			a.filterPrompt()
		case k == keyEsc:
			nav.setFilter("")
		}
	}
}

func interactive(mode, view string) {
	lazySymbols = true
	col := &Collector{mode: mode, wake: make(chan struct{}, 1), updated: make(chan struct{}, 1), sampler: &Sampler{}, roots: map[string]map[string]*Node{}}
	app := &App{t: openTerminal(), col: col, seenVersion: -1, view: view, colors: Colors{}}
	defer restoreTerminal()
	go col.run()
	app.loop()
	col.update(func() { col.stopped = true })
	col.wakeUp()
}
