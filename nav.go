package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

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
	focus               string
	picked              bool
	held                []*Node
	filter              string
	open                map[string]bool
}

func newNav(root *Node) *Nav {
	v := &Nav{full: root, root: root}
	v.focusAt(0)
	return v
}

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
	v.focus, v.held = "", nil
	if len(r) > 0 {
		v.focus, v.held = v.key(r[v.cursor]), r[v.cursor]
	}
	v.show(v.cursor)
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
	v.picked = true
	t := v.focusedTrail()
	if t == nil || len(lastOf(t).Children) == 0 || v.expanded(t) {
		return false
	}
	v.setOpen(t, true)
	return true
}

func (v *Nav) collapse() bool {
	v.picked = true
	t := v.focusedTrail()
	if t == nil {
		return false
	}
	if v.expanded(t) {
		v.setOpen(t, false)
		if !v.expanded(t) {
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
	v.picked = true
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
	i := slices.Index(mapf(r, v.key), v.focus)
	if i < 0 {
		return nil
	}
	v.cursor, v.held = i, r[i]
	return r[i]
}

func (v *Nav) focused() *Node {
	if t := v.focusedTrail(); t != nil {
		return lastOf(t)
	}
	return nil
}

func crumbs(nodes []*Node) string { return strings.Join(mapf(nodes, (*Node).crumb), " > ") }

func (v *Nav) zoomIn(tree *Node) bool {
	v.picked = true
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
	v.picked = true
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

func (v *Nav) move(by int) {
	v.picked = true
	i := v.focusRow()
	if i < 0 && by > 0 {
		i = v.cursor - 1
	} else if i < 0 {
		i = v.cursor
	}
	v.focusAt(i + by)
}

func (v *Nav) setFilter(text string) {
	f := v.focused()
	v.filter = text
	if v.focusedTrail() != nil {
		v.show(v.cursor)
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
	v.focusedTrail()
	v.full = root
	v.rebuild()
	v.truncatePath()
	if v.held != nil && v.focusRow() < 0 {
		if i := slices.IndexFunc(v.list(), func(n *Node) bool { return n.step() == lastOf(v.held).step() }); i >= 0 {
			v.focus = v.key(v.rows()[i])
		}
	}
	v.focusedTrail()
	if !v.picked {
		v.focusAt(0)
	}
}

func (v *Nav) toTop() {
	v.top = 0
	if v.focusedTrail() == nil {
		v.focusAt(0)
	}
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
