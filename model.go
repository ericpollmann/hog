package main

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	macOS                            = "macOS"
	whereSep                         = "\t"
	restLabel                        = "rest of this name"
	noPid                            = -1
	sameShown                        = 3
	maxSegments                      = 12
	otherColor, restColor, freeColor = 250, 244, 240
)

var (
	fixedColors  = map[string]int{"macOS": 33, "Google Chrome": 214}
	palette      = []int{39, 208, 41, 199, 226, 141, 51, 203, 118, 165, 190, 45, 202, 99, 154, 219, 75, 220}
	kernelLabels = [][2]string{
		{"zones", "all kernel pools"}, {"BOOT_STOLEN", "set aside at boot for firmware and GPU"},
		{"MEMORY_PTE", "page tables"}, {"APFS_4K", "file system cache"},
		{"APFS_INODES", "file metadata cache"}, {"APFS_BTREE", "file system index cache"},
		{"COUNT_RESERVED", "kernel safety reserve"}, {"EXCLAVES", "secure subsystems"},
		{"IOGPUFamily", "GPU driver"}, {"IOSurface", "graphics buffers shared between apps and GPU"},
		{"AGX", "GPU driver"}, {"DCP", "display controller"},
		{"DART", "device memory protection tables"}, {"KERNELCACHE", "kernel code"},
		{"vnodes", "open and recent file records"}, {"vm.pages.array", "one entry per RAM page"},
		{"vm.objects", "mapped memory records"}, {"VM.map.entries", "memory region records for every process"},
		{"VM.map.nodes", "lookup index for memory region records"}, {"MTAG", "memory tagging"},
		{"audio", "audio driver"}, {"ubc_info", "file cache records"},
		{"namecache", "file name lookup cache"}, {"VM_KERN_MEMORY_IOKIT", "driver framework"},
	}
	bundleRe = regexp.MustCompile(`/([^/]+)\.app/`)
)

func kernelLabel(name string) string {
	d := ""
	for _, kv := range kernelLabels {
		if strings.Contains(name, kv[0]) {
			d = kv[1]
		}
	}
	return d
}

func base(p string) string { return p[strings.LastIndexByte(p, '/')+1:] }

func exeName(p string) string {
	if b := base(p); len(b) > 1 && b[0] == '-' {
		return b[1:]
	}
	return base(p)
}

func bundle(p string) string {
	if m := bundleRe.FindStringSubmatch(p); m != nil {
		return m[1]
	}
	return exeName(p)
}

func mapf[T, U any](s []T, f func(T) U) []U {
	out := make([]U, len(s))
	for i, x := range s {
		out[i] = f(x)
	}
	return out
}

func lastOf[T any](s []T) T { return s[len(s)-1] }

type Proc struct {
	Ppid int
	Path string
}

type Info struct {
	Mode, View              string
	Total, Free, Idle, Boot float64
}

type step struct {
	Pid  int
	Name string
}

type Node struct {
	Name, Label, Kind, Where string
	Size, Self               float64
	HasSelf, Unknown         bool
	Pid, Count               int
	Children                 []*Node
	Info                     *Info
}

func newNode(name string, size float64, label, kind string, pid int, children []*Node) *Node {
	n := &Node{Name: name, Size: size, Kind: kind, Pid: pid, Count: 1, Children: children}
	n.Label, n.Where, _ = strings.Cut(label, whereSep)
	return n
}

func group(name, label string, nodes []*Node) *Node {
	g := newNode(name, sumSize(nodes), label, "group", noPid, nodes)
	g.Count = len(nodes)
	return g
}

func (n *Node) hasPid() bool { return n.Pid >= 0 }

func (n *Node) step() step { return step{n.Pid, n.Name} }

func (n *Node) title() string {
	if n.Count > 1 {
		return fmt.Sprintf("%s x%d", n.Name, n.Count)
	}
	return n.Name
}

func (n *Node) crumb() string {
	if n.hasPid() {
		return fmt.Sprintf("%s %d", n.title(), n.Pid)
	}
	return n.title()
}

func (n *Node) pids() []int {
	var out []int
	if n.hasPid() {
		out = append(out, n.Pid)
	}
	for _, c := range n.Children {
		out = append(out, c.pids()...)
	}
	return out
}

func sumSize(nodes []*Node) float64 {
	s := 0.0
	for _, n := range nodes {
		s += n.Size
	}
	return s
}

func bySize(a, b *Node) int {
	return cmp.Or(cmp.Compare(b.Size, a.Size), strings.Compare(a.Name, b.Name), cmp.Compare(max(a.Pid, 0), max(b.Pid, 0)))
}

func (n *Node) sort() *Node {
	slices.SortStableFunc(n.Children, bySize)
	for _, c := range n.Children {
		c.sort()
	}
	return n
}

type groups[V any] struct {
	keys []string
	m    map[string][]V
}

func (g *groups[V]) add(k string, v V) {
	if g.m == nil {
		g.m = map[string][]V{}
	}
	if _, ok := g.m[k]; !ok {
		g.keys = append(g.keys, k)
	}
	g.m[k] = append(g.m[k], v)
}

func groupPids(procs map[int]Proc, top func(pid int, p Proc) bool) (out groups[int]) {
	pids := slices.Sorted(maps.Keys(procs))
	for _, pid := range pids {
		if p := procs[pid]; pid != 0 && top(pid, p) {
			out.add(bundle(p.Path), pid)
		}
	}
	return out
}

func programNodes(procs map[int]Proc, value map[int]float64, roles map[int]string) []*Node {
	progs := groupPids(procs, func(int, Proc) bool { return true })
	var out []*Node
	for _, gname := range progs.keys {
		var byExe groups[*Node]
		for _, p := range progs.m[gname] {
			name := exeName(procs[p].Path)
			byExe.add(name, newNode(name, value[p], roles[p], "proc", p, nil))
		}
		var kids []*Node
		for _, name := range byExe.keys {
			if ps := byExe.m[name]; len(ps) == 1 || len(byExe.keys) == 1 {
				kids = append(kids, ps...)
			} else {
				kids = append(kids, group(name, "", ps))
			}
		}
		out = append(out, newNode(gname, sumSize(kids), "", "program", noPid, kids))
	}
	return out
}

func foldSameName(nodes []*Node) []*Node {
	var byName groups[*Node]
	for _, n := range nodes {
		byName.add(n.Name, n)
	}
	var out []*Node
	for _, name := range byName.keys {
		g := byName.m[name]
		if len(g) <= 2*sameShown {
			out = append(out, g...)
			continue
		}
		slices.SortStableFunc(g, bySize)
		out = append(append(out, g[:sameShown]...), group(name, restLabel, g[sameShown:]))
	}
	return out
}

func treeNodes(procs map[int]Proc, value map[int]float64, roles map[int]string) []*Node {
	kidsOf, seen := map[int][]int{}, map[int]bool{}
	tops := groupPids(procs, func(pid int, p Proc) bool {
		_, ok := procs[p.Ppid]
		if p.Ppid <= 1 || !ok || p.Ppid == pid {
			return true
		}
		kidsOf[p.Ppid] = append(kidsOf[p.Ppid], pid)
		return false
	})
	var node func(int) *Node
	node = func(pid int) *Node {
		seen[pid] = true
		var kids []*Node
		for _, c := range kidsOf[pid] {
			if !seen[c] {
				kids = append(kids, node(c))
			}
		}
		n := newNode(exeName(procs[pid].Path), 0, roles[pid], "proc", pid, foldSameName(kids))
		n.Self, n.HasSelf = value[pid], true
		n.Size = n.Self + sumSize(n.Children)
		return n
	}
	var out []*Node
	for _, name := range tops.keys {
		if nodes := mapf(tops.m[name], node); len(nodes) == 1 {
			nodes[0].Name = name
			out = append(out, nodes[0])
		} else {
			out = append(out, group(name, "", nodes))
		}
	}
	return out
}

func processNodes(procs map[int]Proc, value map[int]float64, roles map[int]string, view string) []*Node {
	if view == "tree" {
		return treeNodes(procs, value, roles)
	}
	return programNodes(procs, value, roles)
}

type Zprint struct{ T, W, ZN, KS map[string]int }

func macosMemNode(z Zprint) *Node {
	sizes := slices.SortedFunc(maps.Keys(z.KS), func(a, b string) int { return cmp.Or(cmp.Compare(z.KS[b], z.KS[a]), strings.Compare(a, b)) })
	top3 := mapf(sizes[:min(3, len(sizes))], func(k string) string { return fmt.Sprintf("%s %dM", k, z.KS[k]/1024) })
	var zones, wired []*Node
	for name, kb := range z.ZN {
		if name != "kalloc" {
			zones = append(zones, newNode(name, float64(kb), kernelLabel(name), "zone", noPid, nil))
			continue
		}
		var pools []*Node
		for k, v := range z.KS {
			pools = append(pools, newNode(k+" bytes", float64(v), "kalloc block size", "pool", noPid, nil))
		}
		label := "general kernel allocations, by block size (" + strings.Join(top3, ", ") + ")"
		zones = append(zones, newNode("kalloc", float64(kb), label, "zone", noPid, pools))
	}
	for name, kb := range z.W {
		w := newNode(name, float64(kb), kernelLabel(name), "wired", noPid, nil)
		if name == "zones" {
			w.Children = zones
		}
		wired = append(wired, w)
	}
	return newNode(macOS, float64(z.T["VM_KERN_COUNT_WIRED"]), "wired kernel memory", "macos", noPid, wired)
}

func buildMemTree(z Zprint, mem map[int]float64, procs map[int]Proc, roles map[int]string, free float64, view string) *Node {
	total := float64(z.T["VM_KERN_COUNT_MANAGED"])
	root := newNode("All memory", total, "", "root", noPid, append(processNodes(procs, mem, roles, view), macosMemNode(z)))
	root.Info = &Info{Mode: "mem", Total: total, Free: free, View: view, Boot: float64(z.T["VM_KERN_COUNT_WIRED_BOOT"])}
	return root.sort()
}

func buildRateTree(m *rateMode, rates map[int]float64, procs map[int]Proc, roles map[int]string, kernel, capacity, busy float64, note, view string) *Node {
	kids := processNodes(procs, rates, roles, view)
	if m.kernel {
		label := "kernel_task"
		if note != "" {
			label += " (" + note + ")"
		}
		mac := newNode(macOS, kernel, label, "macos", noPid, nil)
		mac.Unknown = note != ""
		kids = append(kids, mac)
	}
	total := cmp.Or(capacity, busy)
	root := newNode("All "+m.title, total, "", "root", noPid, kids)
	root.Info = &Info{Mode: m.name, Total: total, Idle: max(0, total-busy), View: view}
	return root.sort()
}

func matchesSelf(n *Node, text string) bool {
	return strings.Contains(strings.ToLower(n.Name), text) || strings.Contains(strings.ToLower(n.Label), text) ||
		(n.hasPid() && text == strconv.Itoa(n.Pid))
}

func nodeMatches(n *Node, text string) bool {
	return text == "" || matchesSelf(n, text) || slices.ContainsFunc(n.Children, func(c *Node) bool { return nodeMatches(c, text) })
}

func filteredPids(n *Node, text string) []int {
	if text == "" || matchesSelf(n, text) {
		return n.pids()
	}
	var out []int
	for _, c := range n.Children {
		out = append(out, filteredPids(c, text)...)
	}
	return out
}

func findChild(children []*Node, s step) int {
	if i := slices.IndexFunc(children, func(c *Node) bool { return c.Pid == s.Pid && (c.hasPid() || c.Name == s.Name) }); i >= 0 {
		return i
	}
	return slices.IndexFunc(children, func(c *Node) bool { return c.Name == s.Name })
}

func walkTrails(nodes []*Node, trail []*Node, descend func([]*Node) bool, visit func([]*Node)) {
	for _, c := range nodes {
		t := append(slices.Clip(trail), c)
		visit(t)
		if descend(t) {
			walkTrails(c.Children, t, descend, visit)
		}
	}
}

func pidTrails(root *Node) map[int][]*Node {
	out := map[int][]*Node{}
	walkTrails(root.Children, nil, func([]*Node) bool { return true }, func(t []*Node) {
		if lastOf(t).hasPid() {
			out[lastOf(t).Pid] = t
		}
	})
	return out
}

func findPid(n *Node, pid int) []*Node { return pidTrails(n)[pid] }

func scopedRoot(full *Node, pids []int, title string) *Node {
	trails, want, seen := pidTrails(full), map[int]bool{}, map[int]bool{}
	for _, p := range pids {
		want[p] = true
	}
	var kids []*Node
	for _, p := range pids {
		t := trails[p]
		if seen[p] || t == nil || slices.ContainsFunc(t[:len(t)-1], func(n *Node) bool { return n.hasPid() && want[n.Pid] }) {
			continue
		}
		seen[p] = true
		kids = append(kids, lastOf(t))
	}
	slices.SortStableFunc(kids, bySize)
	r := newNode(full.title()+" > "+title, sumSize(kids), "", "scope", noPid, kids)
	r.Info = full.Info
	return r
}

type scope struct {
	pids                []int
	title               string
	depth               int
	backPath            []step
	backCursor, backTop int
	back                *step
}

type Nav struct {
	full, root          *Node
	scope               *scope
	path                []step
	cursor, top, height int
	focus, focusName    string
	gone                string
	filter              string
	open                map[string]bool
}

func newNav(root *Node) *Nav { return &Nav{full: root, root: root} }

func (v *Nav) view() string { return v.root.Info.View }

func (v *Nav) chain() []*Node {
	nodes := []*Node{v.root}
	for _, s := range v.path {
		kids := lastOf(nodes).Children
		i := findChild(kids, s)
		if i < 0 {
			break
		}
		nodes = append(nodes, kids[i])
	}
	return nodes
}

func (v *Nav) current() *Node { return lastOf(v.chain()) }

func (v *Nav) rows() [][]*Node {
	var out [][]*Node
	walkTrails(v.current().Children, nil, v.expanded, func(t []*Node) {
		if nodeMatches(lastOf(t), v.filter) {
			out = append(out, t)
		}
	})
	return out
}

func (v *Nav) key(t []*Node) string {
	return fmt.Sprint(v.view(), append(slices.Clip(v.path), mapf(t, (*Node).step)...))
}

func (v *Nav) expanded(t []*Node) bool {
	c := lastOf(t)
	open, set := v.open[v.key(t)]
	switch {
	case len(c.Children) == 0:
		return false
	case v.filter != "" && nodeMatches(c, v.filter):
		return true
	case set:
		return open
	}
	return v.view() == "tree" && c.Label != restLabel && (len(v.path) > 0 || v.scope != nil || len(t) > 1)
}

func (v *Nav) setOpen(t []*Node, open bool) {
	if v.open == nil {
		v.open = map[string]bool{}
	}
	v.open[v.key(t)] = open
}

func (v *Nav) rowIndex(t []*Node) int { return slices.Index(mapf(v.rows(), v.key), v.key(t)) }

func (v *Nav) focusRow() int { return slices.Index(mapf(v.rows(), v.key), v.focus) }

func (v *Nav) show(i int) {
	if v.height > 0 {
		v.top = min(v.top, i, max(len(v.rows())-v.height, 0))
		v.top = max(v.top, i-v.height+1, 0)
	}
}

func (v *Nav) focusAt(i int) {
	r := v.rows()
	v.cursor = max(0, min(i, len(r)-1))
	v.focus, v.focusName = "", ""
	if len(r) > 0 {
		v.focus, v.focusName = v.key(r[v.cursor]), lastOf(r[v.cursor]).crumb()
	}
	v.show(v.cursor)
}

func (v *Nav) syncCursor() {
	if i := v.focusRow(); i >= 0 {
		v.cursor = i
		v.show(i)
	} else {
		v.focusAt(v.cursor)
	}
}

func (v *Nav) refocus(t []*Node) {
	for n := len(t); n > 0; n-- {
		if i := v.rowIndex(t[:n]); i >= 0 {
			v.focusAt(i)
			return
		}
	}
}

func (v *Nav) expand() bool {
	t := v.focusedTrail()
	if t == nil || len(lastOf(t).Children) == 0 || v.expanded(t) {
		return false
	}
	v.setOpen(t, true)
	return true
}

func (v *Nav) collapse() bool {
	t := v.focusedTrail()
	if t == nil {
		return false
	}
	if v.expanded(t) {
		v.setOpen(t, false)
		if !v.expanded(t) {
			v.syncCursor()
			return true
		}
	}
	if len(t) == 1 {
		return false
	}
	v.refocus(t[:len(t)-1])
	return true
}

func (v *Nav) setAll(open bool) {
	f := v.focusedTrail()
	walkTrails(v.current().Children, nil, func([]*Node) bool { return true }, func(t []*Node) {
		if c := lastOf(t); len(c.Children) > 0 && (!open || c.Label != restLabel) {
			v.setOpen(t, open)
		}
	})
	v.refocus(f)
}

func (v *Nav) list() []*Node { return mapf(v.rows(), lastOf) }

func (v *Nav) indexOf(s step) int { return findChild(v.list(), s) }

func (v *Nav) focusedTrail() []*Node {
	r := v.rows()
	if i := slices.Index(mapf(r, v.key), v.focus); i >= 0 {
		return r[i]
	}
	if v.focus != "" {
		v.gone = v.focusName
	}
	if len(r) == 0 {
		v.focus, v.focusName = "", ""
		return nil
	}
	v.focusAt(v.cursor)
	return r[v.cursor]
}

func (v *Nav) focused() *Node {
	if t := v.focusedTrail(); t != nil {
		return lastOf(t)
	}
	return nil
}

func crumbs(nodes []*Node) string { return strings.Join(mapf(nodes, (*Node).crumb), " > ") }

func (v *Nav) zoomIn(tree *Node) bool {
	t := v.focusedTrail()
	if t == nil {
		return false
	}
	if f := lastOf(t); len(f.Children) == 0 {
		if tree == nil || !f.hasPid() || v.view() != "program" {
			return false
		}
		found := findPid(tree, f.Pid)
		if found == nil || len(lastOf(found).Children) == 0 {
			return false
		}
		v.enterScope(tree, []int{f.Pid}, crumbs(v.chain()[1:]), 1)
		v.path = mapf(v.root.Children[:min(1, len(v.root.Children))], (*Node).step)
		v.focusAt(0)
		return true
	}
	v.path = append(v.path, mapf(t, (*Node).step)...)
	v.top = 0
	v.focusAt(0)
	return true
}

func (v *Nav) zoomOut(program *Node) bool {
	if v.scope != nil && len(v.path) <= v.scope.depth {
		if program != nil {
			v.leaveScope(program)
		}
		return program != nil
	}
	if len(v.path) == 0 {
		return false
	}
	s := lastOf(v.path)
	v.path = v.path[:len(v.path)-1]
	v.top = 0
	v.focusAt(max(v.indexOf(s), 0))
	return true
}

func (v *Nav) move(by int) { v.focusAt(v.cursor + by) }

func (v *Nav) setFilter(text string) {
	f := v.focused()
	v.filter = text
	if v.focusRow() >= 0 {
		v.syncCursor()
	} else if f != nil {
		v.focusAt(max(v.indexOf(f.step()), 0))
	} else {
		v.focusAt(0)
	}
}

func (v *Nav) rebuild() {
	v.root = v.full
	if v.scope != nil {
		v.root = scopedRoot(v.full, v.scope.pids, v.scope.title)
	}
}

func (v *Nav) enterScope(root *Node, pids []int, title string, depth int) {
	s := &scope{pids: pids, title: title, depth: depth, backPath: slices.Clone(v.path), backCursor: v.cursor, backTop: v.top}
	if f := v.focused(); f != nil {
		st := f.step()
		s.back = &st
	}
	v.scope, v.full = s, root
	v.rebuild()
	v.path, v.top = nil, 0
	v.focusAt(0)
}

func (v *Nav) truncatePath() { v.path = v.path[:len(v.chain())-1] }

func (v *Nav) leaveScope(root *Node) {
	s := v.scope
	v.scope, v.full = nil, root
	v.rebuild()
	v.path = slices.Clone(s.backPath)
	v.truncatePath()
	v.top = s.backTop
	i := s.backCursor
	if s.back != nil {
		if j := v.indexOf(*s.back); j >= 0 {
			i = j
		}
	}
	v.focusAt(i)
}

func (v *Nav) switchRoot(root *Node) {
	if v.scope != nil {
		v.leaveScope(root)
		return
	}
	f, view := v.focused(), v.view()
	var fpids []int
	if f != nil {
		fpids = f.pids()
	}
	if len(v.path) > 0 && view == "program" {
		chain := v.chain()
		cur := lastOf(chain)
		if pids := cur.pids(); len(pids) > 0 {
			parts := mapf(chain[1:len(chain)-1], (*Node).title)
			last := cur.Name
			if len(pids) > 1 {
				last += fmt.Sprintf(" x%d", len(pids))
			}
			v.enterScope(root, pids, strings.Join(append(parts, last), " > "), 0)
			if len(fpids) > 0 {
				v.focusAt(max(slices.IndexFunc(v.rows(), func(t []*Node) bool { return lastOf(t).Pid == fpids[0] }), 0))
			}
			return
		}
	}
	if len(v.path) > 0 && view == "tree" && len(fpids) > 0 {
		if trail := findPid(root, fpids[0]); len(trail) >= 2 {
			v.full = root
			v.rebuild()
			v.path, v.top = mapf(trail[:len(trail)-1], (*Node).step), 0
			v.focusAt(max(v.indexOf(lastOf(trail).step()), 0))
			return
		}
	}
	v.full = root
	v.rebuild()
	v.path, v.top = nil, 0
	if f == nil {
		v.focusAt(0)
		return
	}
	target := f
	if len(fpids) > 0 {
		if trail := findPid(root, fpids[0]); trail != nil {
			target = trail[0]
		}
	}
	v.focusAt(max(v.indexOf(target.step()), 0))
}

func (v *Nav) setRoot(root *Node) {
	t := v.focusedTrail()
	v.full = root
	v.rebuild()
	v.truncatePath()
	if t != nil && v.focusRow() < 0 {
		if i := v.indexOf(lastOf(t).step()); i >= 0 {
			v.focus = v.key(v.rows()[i])
		}
	}
	v.focusedTrail()
}

func (v *Nav) holds(key string) bool { return v.focus == key && v.focusRow() >= 0 }

func (v *Nav) killTarget() (pids []int, what, refusal string) {
	f := v.focused()
	if f == nil {
		return nil, "", ""
	}
	if slices.Contains([]string{"macos", "wired", "zone", "pool"}, f.Kind) || slices.ContainsFunc(v.chain(), func(n *Node) bool { return n.Kind == "macos" }) {
		return nil, "", "Refusing to kill macOS kernel memory or kernel_task."
	}
	pids = slices.DeleteFunc(filteredPids(f, v.filter), func(p int) bool { return p <= 1 || p == os.Getpid() })
	if len(pids) == 0 {
		return nil, "", "Nothing to kill."
	}
	what = f.title()
	switch {
	case len(pids) != len(f.pids()) && len(pids) == 1:
		what = fmt.Sprintf("pid %d matching \"%s\" in %s", pids[0], v.filter, what)
	case len(pids) != len(f.pids()):
		what = fmt.Sprintf("%d pids matching \"%s\" in %s", len(pids), v.filter, what)
	case len(pids) <= 5:
		what += " (pid " + joinInts(pids, ", ") + ")"
	default:
		what += fmt.Sprintf(" (%d pids)", len(pids))
	}
	return pids, what, ""
}

func fmtSize(v float64, mode string) string {
	if m := modeNamed(mode); m != nil {
		return m.format(v)
	}
	return fmt.Sprintf("%5.1f GB", v/1048576)
}

func sizeText(n *Node, mode string) string {
	if !n.Unknown {
		return fmtSize(n.Size, mode)
	}
	zero := fmtSize(0, mode)
	end := strings.LastIndexAny(zero, "0123456789") + 1
	return fmt.Sprintf("%*s", end, "?") + zero[end:]
}

func rowLabel(n *Node, mode string) string {
	if !n.HasSelf || len(n.Children) == 0 {
		return n.Label
	}
	own := "self " + strings.TrimSpace(fmtSize(n.Self, mode))
	if n.Label != "" {
		return own + "  " + n.Label
	}
	return own
}

var viewTexts = map[string][2]string{"tree": {"by process tree", "process trees"}, "program": {"by program", "programs"}}

type Colors map[string]int

func (c Colors) get(atRoot bool, name string, index int) int {
	if !atRoot {
		return palette[index%len(palette)]
	}
	if v, ok := fixedColors[name]; ok {
		return v
	}
	if _, ok := c[name]; !ok {
		c[name] = palette[len(c)%len(palette)]
	}
	return c[name]
}

type part struct {
	size  float64
	color int
	text  string
}

func barSegments(parts []part, total float64, cols int) []int {
	done, drawn := 0.0, 0
	if total == 0 {
		total = 1
	}
	out := make([]int, len(parts))
	for i, p := range parts {
		done += p.size
		out[i] = max(int(done/total*float64(cols)+0.5)-drawn, 0)
		drawn += out[i]
	}
	return out
}

func viewBarParts(n *Node, kids []*Node, colors Colors, atRoot bool, shown int, otherText string) (parts []part, total float64, legend []part) {
	used, other := 0.0, 0.0
	for i, c := range kids {
		if i < shown {
			parts = append(parts, part{c.Size, colors.get(atRoot, c.Name, i), "█"})
			used += c.Size
		} else {
			other += c.Size
		}
	}
	if other != 0 || otherText != "" {
		legend = append(legend, part{0, otherColor, cmp.Or(otherText, "▓ other")})
	}
	parts = append(parts, part{other, otherColor, "▓"})
	switch {
	case n.Kind == "root" && n.Info.Mode == "mem":
		total = n.Info.Total
		parts = append(parts, part{max(total-used-other-n.Info.Free, 0), restColor, "▒"}, part{n.Info.Free, freeColor, "░"})
		legend = append(legend, part{0, restColor, "▒ file cache, compressed, other"}, part{0, freeColor, "░ free"})
	case n.Kind == "root":
		total = n.Info.Total
		parts = append(parts, part{n.Info.Idle, freeColor, "░"})
		if modeNamed(n.Info.Mode).capacity > 0 {
			legend = append(legend, part{0, freeColor, "░ idle"})
		}
	default:
		total = max(n.Size, used+other)
		rest := total - used - other
		parts = append(parts, part{rest, restColor, "▒"})
		if rest > total*0.01 {
			legend = append(legend, part{0, restColor, map[bool]string{true: "▒ self", false: "▒ not itemized"}[n.HasSelf]})
		}
	}
	return parts, total, legend
}
