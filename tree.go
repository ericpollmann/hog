package main

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	macOS     = "macOS"
	whereSep  = "\t"
	restLabel = "rest of this name"
	noPid     = -1
	sameShown = 3
)

var (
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
	name := full.title()
	if title != "" {
		name += " > " + title
	}
	r := newNode(name, sumSize(kids), "", "scope", noPid, kids)
	r.Info = full.Info
	return r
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
