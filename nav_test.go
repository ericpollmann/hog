package main

import (
	"fmt"
	"maps"
	"slices"
	"testing"
)

func focusName(v *Nav, name string) { v.focusAt(slices.Index(names(v.list()), name)) }
func focusPid(v *Nav, pid int)      { v.focusAt(slices.Index(pidsOf(v.list()), pid)) }
func chainIs(v *Nav, want ...string) bool {
	return slices.Equal(names(v.chain()), want)
}
func depths(rows [][]*Node) [][2]int {
	return mapf(rows, func(t []*Node) [2]int { return [2]int{lastOf(t).Pid, len(t) - 1} })
}

func TestZoomFollowsFocusAcrossRebuilds(t *testing.T) {
	nav := newNav(memTree(desktopMem, desktopProcs, "program"))
	check(t, nav.focused().Name == "macOS")
	nav.move(4)
	nav.move(-3)
	check(t, nav.focused().Name == "Google Chrome")
	check(t, nav.zoomIn(nil) && nav.focused().Name == "Google Chrome Helper (Renderer)")
	check(t, nav.zoomIn(nil) && nav.focused().Pid == 101)
	nav.move(1)
	check(t, nav.focused().Pid == 102 && !nav.zoomIn(nil))
	check(t, nav.zoomOut(nil) && nav.focused().Name == "Google Chrome Helper (Renderer)")
	nav.zoomIn(nil)
	nav.move(1)

	mem := maps.Clone(desktopMem)
	mem[103], mem[102] = 5*1048576, 2*1048576
	nav.setRoot(memTree(mem, desktopProcs, "program"))
	check(t, chainIs(nav, "All memory", "Google Chrome", "Google Chrome Helper (Renderer)") && nav.focused().Pid == 102 && nav.focusRow() == 0)
	nav.zoomOut(nil)
	nav.zoomOut(nil)
	check(t, nav.focused().Name == "Google Chrome" && nav.focusRow() == 1)

	nav.zoomIn(nil)
	noChrome := maps.Clone(desktopProcs)
	maps.DeleteFunc(noChrome, func(pid int, _ Proc) bool { return pid >= 100 && pid <= 102 })
	nav.setRoot(memTree(mem, noChrome, "program"))
	check(t, len(nav.chain()) == 1 && nav.focused() == nil && lastOf(nav.held).Name == "Google Chrome Helper (Renderer)")
}

func TestFilter(t *testing.T) {
	procs := maps.Clone(desktopProcs)
	delete(procs, 100)
	nav := newNav(memTree(desktopMem, procs, "program"))
	nav.setFilter("window")
	check(t, slices.Equal(names(nav.list()), []string{"WindowServer", "WindowServer"}) && nav.expanded(nav.rows()[0]), names(nav.list()))
	nav.setFilter("helper o")
	check(t, slices.Equal(names(nav.list()), []string{"helper one", "helper one"}) && slices.Equal(filteredPids(nav.focused(), "helper o"), []int{104}))

	nav = newNav(memTree(desktopMem, procs, "tree"))
	nav.setFilter("helper o")
	check(t, slices.Equal(names(nav.list()), []string{"WindowServer", "helper one"}), names(nav.list()))
	check(t, slices.Equal(sortedInts(filteredPids(nav.focused(), "window")), []int{103, 104}))
	nav.setFilter("")
	check(t, nav.focused().Name == "WindowServer")
}

func TestTreeRows(t *testing.T) {
	mem := terminalMem()
	tree := memTree(mem, allProcs(), "tree")
	tv := newNav(tree)
	check(t, len(tv.rows()) == len(tree.Children))
	tv.setAll(true)
	i := slices.Index(pidsOf(tv.list()), 200)
	check(t, slices.Equal(depths(tv.rows()[i:i+9]), [][2]int{{200, 0}, {201, 1}, {202, 2}, {204, 3}, {207, 4}, {206, 4}, {203, 3}, {205, 4}, {208, 1}}))
	tv.focusAt(i + 3)
	check(t, tv.zoomIn(nil) && slices.Equal(titles(tv.chain()), []string{"All memory", "iTerm", "login", "zsh", "node"}))
	check(t, slices.Equal(depths(tv.rows()), [][2]int{{207, 0}, {206, 0}}))
	tv.move(1)
	check(t, tv.focused().Pid == 206 && !tv.zoomIn(nil))
	check(t, tv.zoomOut(nil) && tv.focused().Pid == 204 && tv.current().Pid == 202)
	check(t, slices.Equal(depths(tv.rows()), [][2]int{{204, 0}, {207, 1}, {206, 1}, {203, 0}, {205, 1}}))
	tv.zoomOut(nil)
	tv.zoomOut(nil)
	tv.zoomOut(nil)
	check(t, len(tv.path) == 0 && tv.focused().Pid == 200)

	tv.focusAt(i + 5)
	grown := maps.Clone(mem)
	grown[203] = 5000
	tv.setRoot(memTree(grown, allProcs(), "tree"))
	check(t, tv.focused().Pid == 206 && tv.focusRow() == i+7, tv.focusRow())

	tv.setFilter("207")
	filtered := mapf(tv.rows(), func(r []*Node) string { return fmt.Sprintf("%s/%d", lastOf(r).Name, len(r)-1) })
	check(t, slices.Equal(filtered, []string{"iTerm/0", "login/1", "zsh/2", "node/3", "cat/4"}), filtered)
	tv.focusAt(4)
	tv.setFilter("")
	check(t, tv.focused().Pid == 207)

	var fold []*Node
	for k := range 8 {
		fold = append(fold, node("r", float64(k), 10+k, node("x", 0, 30+k)))
	}
	root := newNode("All memory", 0, "", "root", noPid, []*Node{node("p", 1, 1, foldSameName(fold)...)})
	root.Info = &Info{View: "tree"}
	fn := newNav(root.sort())
	fn.setAll(true)
	check(t, slices.Equal(titles(fn.list()), []string{"p", "r x5", "r", "x", "r", "x", "r", "x"}), titles(fn.list()))
	fn.focusAt(1)
	check(t, fn.zoomIn(nil) && slices.Equal(sortedInts(pidsOf(fn.list())), []int{10, 11, 12, 13, 14, 30, 31, 32, 33, 34}))
}

func TestExpandCollapse(t *testing.T) {
	en := newNav(memTree(terminalMem(), allProcs(), "program"))
	focusName(en, "Google Chrome")
	n0 := len(en.rows())
	check(t, !en.expanded(en.focusedTrail()) && en.expand() && !en.expand() && len(en.rows()) > n0)
	en.move(1)
	f := en.focused().step()
	en.setRoot(memTree(terminalMem(), allProcs(), "program"))
	check(t, en.focused().step() == f && len(en.focusedTrail()) == 2)
	check(t, en.collapse() && en.focused().Name == "Google Chrome" && en.collapse() && len(en.rows()) == n0 && !en.collapse())

	tc := newNav(memTree(terminalMem(), allProcs(), "tree"))
	top := len(tc.rows())
	tc.setAll(true)
	focusPid(tc, 207)
	tc.setAll(false)
	check(t, len(tc.rows()) == top && tc.focused().Name == "iTerm")
}

func TestSwitchView(t *testing.T) {
	procs := allProcs()
	procs[209] = Proc{203, "/usr/local/bin/node"}
	mem := terminalMem()
	prog, tree := memTree(mem, procs, "program"), memTree(mem, procs, "tree")

	v := newNav(prog)
	focusName(v, "node")
	check(t, v.zoomIn(nil) && slices.Equal(pidsOf(v.list()), []int{204, 203, 209}))
	v.move(2)
	v.switchRoot(tree)
	check(t, v.view() == "tree" && v.root.title() == "All memory > node x3", v.root.title())
	check(t, slices.Equal(sortedInts(pidsOf(v.root.Children)), []int{203, 204}) && v.focused().Pid == 209)
	v.switchRoot(prog)
	check(t, chainIs(v, "All memory", "node") && v.focused().Pid == 209 && v.scope == nil)
	v.switchRoot(tree)
	check(t, !v.zoomOut(nil) && v.zoomOut(prog) && v.view() == "program" && v.focused().Pid == 209)

	v = newNav(prog)
	focusName(v, "macOS")
	v.switchRoot(tree)
	check(t, len(v.path) == 0 && v.focused().Name == "macOS")
	v.switchRoot(prog)
	focusName(v, "Google Chrome")
	v.zoomIn(nil)
	v.switchRoot(tree)
	check(t, v.root.title() == "All memory > Google Chrome x3" && slices.Equal(pidsOf(v.root.Children), []int{100}) && v.focused().Pid == 101)

	v = newNav(tree)
	focusPid(v, 200)
	v.zoomIn(nil)
	focusPid(v, 204)
	v.switchRoot(prog)
	check(t, chainIs(v, "All memory", "node") && v.focused().Pid == 204)
	v.switchRoot(tree)
	check(t, v.scope != nil && v.focused().Pid == 204)
}

func TestZoomIntoProcessTree(t *testing.T) {
	procs := allProcs()
	procs[209] = Proc{203, "/usr/local/bin/node"}
	mem := terminalMem()
	prog, tree := memTree(mem, procs, "program"), memTree(mem, procs, "tree")
	heavy := maps.Clone(mem)
	heavy[203] = 9000

	v := newNav(prog)
	focusName(v, "zsh")
	check(t, v.zoomIn(nil) && v.focused().Pid == 202 && !v.zoomIn(nil))
	check(t, v.zoomIn(tree) && v.view() == "tree" && slices.Equal(titles(v.chain()), []string{"All memory > zsh", "zsh"}))
	v.setRoot(memTree(heavy, procs, "tree"))
	check(t, v.current().Pid == 202 && lastOf(v.rows()[0]).Pid == 203)
	v.setRoot(buildRateTree(modeNamed("cpu"), map[int]float64{205: 9}, procs, nil, 1, 1800, 10, "", "tree"))
	check(t, slices.Equal(titles(v.chain()), []string{"All CPU > zsh", "zsh"}) && v.focused().Pid == 204)
	v.setRoot(memTree(heavy, procs, "tree"))
	v.focusAt(0)
	check(t, v.zoomIn(tree) && v.current().Pid == 203)
	check(t, v.zoomOut(prog) && v.current().Pid == 202 && v.view() == "tree" && v.focused().Pid == 203)
	check(t, v.zoomOut(prog) && v.view() == "program" && chainIs(v, "All memory", "zsh") && v.focused().Pid == 202)

	v.zoomIn(tree)
	gone := maps.Clone(procs)
	delete(gone, 202)
	v.setRoot(memTree(mem, gone, "tree"))
	check(t, len(v.path) == 0 && v.zoomOut(prog) && v.focused().Pid == 202)

	ptree := node("All memory", 3, noPid, node("zsh", 3, 1, node("ls", 1, 2)), node("zsh", 1, 5))
	pprog := node("All memory", 3, noPid, node("zsh", 2, 1), node("ls", 1, 5))
	pprog.Info, ptree.Info = &Info{View: "program"}, &Info{View: "tree"}
	v = newNav(pprog)
	v.focusAt(1)
	check(t, !v.zoomIn(ptree) && v.root == pprog)
	v.focusAt(0)
	check(t, v.zoomIn(ptree) && crumbs(v.chain()[1:]) == "zsh 1")
}

func flatRoot(sizes map[int]float64) *Node {
	r := node("All memory", 0, noPid)
	for pid, size := range sizes {
		r.Children = append(r.Children, node(fmt.Sprint("p", pid), size, pid))
	}
	r.Info = &Info{View: "program", Mode: "mem"}
	return r.sort()
}

func TestSelectionAndKillTarget(t *testing.T) {
	sizes := map[int]float64{}
	for pid := range 20 {
		sizes[pid+10] = float64(100 - pid)
	}
	v := newNav(flatRoot(sizes))
	v.height = 5
	v.move(5)
	check(t, v.top == 1 && v.focused().Pid == 15)
	v.move(-4)
	check(t, v.top == 1 && v.focused().Pid == 11)

	sizes[11] = 1
	v.setRoot(flatRoot(sizes))
	check(t, v.focused().Pid == 11 && v.focusRow() == 19 && v.top == 1)
	pids, what, _ := v.killTarget()
	check(t, slices.Equal(pids, []int{11}) && what == "p11 (pid 11)", pids, what)
	v.move(-1)
	check(t, v.focused().Pid == 29 && v.top == 14)

	v.move(-15)
	check(t, v.focused().Pid == 14 && v.focusRow() == 3)
	target := v.focus
	delete(sizes, 14)
	v.setRoot(flatRoot(sizes))
	pids, _, _ = v.killTarget()
	check(t, !v.holds(target) && v.focused() == nil && lastOf(v.held).Pid == 14 && pids == nil)
	v.move(1)
	check(t, v.focused().Pid == 15 && v.focusRow() == 3)

	v.move(5)
	v.setRoot(flatRoot(sizes))
	v.toTop()
	check(t, v.top == 0 && v.focused().Pid == 20)

	mac := newNav(memTree(desktopMem, desktopProcs, "program"))
	_, _, refusal := mac.killTarget()
	check(t, refusal != "", "macOS must not be killable")
}

func TestSelectionFollowsTopUntilMoved(t *testing.T) {
	nav := newNav(memTree(desktopMem, desktopProcs, "program"))
	mem := maps.Clone(desktopMem)
	mem[103] = 5 * 1048576
	nav.setRoot(memTree(mem, desktopProcs, "program"))
	check(t, nav.focusRow() == 0 && nav.focused().Name == "WindowServer", nav.focused().Name)
	nav.move(2)
	picked := nav.focused().Name
	nav.setRoot(memTree(desktopMem, desktopProcs, "program"))
	check(t, nav.focused().Name == picked, picked)
}
