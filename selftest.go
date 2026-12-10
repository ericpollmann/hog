package main

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

const (
	samplePs = `    1     0 /sbin/launchd
  100     1 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome
  101   100 /Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)
  102   100 /Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)
  103     1 /usr/sbin/WindowServer
  104   103 /usr/libexec/helper one
`
	sampleTerm = `  200     1 /Applications/iTerm.app/Contents/MacOS/iTerm2
  201   200 /usr/bin/login
  202   201 -zsh
  203   202 /usr/local/bin/node
  204   202 /usr/local/bin/node
  205   203 /bin/sleep
  206   204 /bin/sleep
  207   204 /bin/cat
  208   200 /usr/bin/login
`
	sampleCmd = `  101 /x/Google Chrome Helper (Renderer) --type=renderer --foo
  102 /x/Google Chrome Helper --type=utility --utility-sub-type=network.mojom.NetworkService
  105 /x/Google Chrome Helper --type=utility --utility-sub-type=data_decoder.mojom.DataDecoderService
  106 /x/Google Chrome Helper --type=gpu-process
  107 /x/Google Chrome Helper --type=renderer --extension-process
  108 /x/Google Chrome Helper --type=crashpad-handler
`
)

func check(ok bool, got ...any) {
	if !ok {
		_, _, line, _ := runtime.Caller(1)
		fmt.Fprintf(os.Stderr, "selftest failed at selftest.go:%d %v\n", line, got)
		os.Exit(1)
	}
}

var (
	sampleZones = []MemZone{{"vm.objects", 900 << 10}, {"maps", 300 << 10}, {"data.kalloc.16", 7152 << 10}, {"kalloc.type1.16", 1000 << 10},
		{"data.kalloc.32", 4144 << 10}, {"data.kalloc.128", 2048 << 10}, {"empty", 0}}
	sampleSites = []MemSite{{0x403, 0, 23887760 << 10, "VM_KERN_COUNT_MANAGED"}, {0x403, 2, 3044016 << 10, "VM_KERN_COUNT_WIRED"},
		{0x403, 9, 592816 << 10, "VM_KERN_COUNT_WIRED_BOOT"}, {0x503, 10, 961424 << 10, "VM_KERN_COUNT_BOOT_STOLEN"},
		{0x600, 12, 1093408 << 10, "VM_KERN_MEMORY_ZONE"}, {0x101, 37, 160 << 10, ""}, {0x102, 0xfffffe0001234000, 86640 << 10, ""},
		{0x500, 0, 0, "com.apple.DMA.idle"}}
)

func pidFields(text string, n int) map[int][]string {
	re := regexp.MustCompile(`(?m)^[ \t]*(\d+)` + strings.Repeat(`[ \t]+([^ \t]+)`, n-2) + `[ \t]+([^ \t].*?)[ \t\r]*$`)
	out := map[int][]string{}
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		out[atoi(m[1])] = m[2:]
	}
	return out
}

func parsePs(text string) map[int]Proc {
	procs := map[int]Proc{}
	for pid, f := range pidFields(text, 3) {
		procs[pid] = Proc{atoi(f[0]), f[1]}
	}
	return procs
}

func names(nodes []*Node) []string  { return mapf(nodes, func(n *Node) string { return n.Name }) }
func titles(nodes []*Node) []string { return mapf(nodes, (*Node).title) }
func pidsOf(nodes []*Node) []int    { return mapf(nodes, func(n *Node) int { return n.Pid }) }
func sortedInts(s []int) []int      { return slices.Sorted(slices.Values(s)) }

func child(n *Node, name string) *Node {
	return n.Children[slices.IndexFunc(n.Children, func(c *Node) bool { return c.Name == name })]
}

func depths(rows [][]*Node) [][2]int {
	return mapf(rows, func(t []*Node) [2]int { return [2]int{lastOf(t).Pid, len(t) - 1} })
}

func node(name string, size float64, pid int, children ...*Node) *Node {
	return newNode(name, size, "", "", pid, children)
}

func approx(a *float64, want float64) bool { return a != nil && math.Abs(*a-want) < 1e-6 }

func selftest() {
	cpuMode := modeNamed("cpu")
	kmods, symbols = map[uint64]string{37: "com.apple.iokit.IOSurface"}, map[uint64]string{0xfffffe0001234000: "audio_active"}
	z := zprintFrom(sampleZones, resolveSites(slices.Clone(sampleSites)))
	check(maps.Equal(z.T, map[string]int{"VM_KERN_COUNT_MANAGED": 23887760, "VM_KERN_COUNT_WIRED": 3044016, "VM_KERN_COUNT_WIRED_BOOT": 592816}), z.T)
	check(maps.Equal(z.W, map[string]int{"VM_KERN_COUNT_BOOT_STOLEN": 961424, "zones": 15544, "com.apple.iokit.IOSurface": 160, "audio_active": 86640}), z.W)
	check(maps.Equal(z.ZN, map[string]int{"vm.objects": 900, "maps": 300, "kalloc": 7152 + 1000 + 4144 + 2048}), z.ZN)
	check(maps.Equal(z.KS, map[string]int{"16": 8152, "32": 4144, "128": 2048}), z.KS)
	unpriv := zprintFrom(mapf(sampleZones, func(z MemZone) MemZone { return MemZone{z.Name, 0} }), sampleSites)
	check(len(unpriv.ZN) == 0 && len(unpriv.KS) == 0 && unpriv.W["zones"] == 1093408, unpriv.W)
	mem := map[int]float64{100: 1048576, 101: 1572864, 102: 2048, 103: 307200, 104: 102400}
	procs := parsePs(samplePs)
	check(strings.HasSuffix(procs[101].Path, "Helper (Renderer)") && procs[104] == Proc{103, "/usr/libexec/helper one"})
	roles := map[int]string{}
	for pid, f := range pidFields(sampleCmd, 2) {
		roles[pid] = chromiumRole(f[0])
	}
	check(maps.Equal(roles, map[int]string{101: "tab or frame", 102: "network", 105: "data decoding", 106: "GPU", 107: "extension",
		108: "crashpad-handler"}), roles)
	check(kernelLabel("VM_KERN_COUNT_BOOT_STOLEN") == "set aside at boot for firmware and GPU" && kernelLabel("audio_active") == "audio driver")
	t := &Transcript{}
	t.feed(`{"type":"ai-title","aiTitle":"Old"}` + "\n" + `{"type":"custom-title","customTitle":"New"}` + "\n" +
		`{"type":"assistant","message":{"id":"m1","usage":{"input_tokens":5,"cache_read_input_tokens":90000,` +
		`"cache_creation_input_tokens":5000,"output_tokens":700}}}` + "\n" +
		`{"type":"assistant","message":{"id":"m1","usage":{"input_tokens":5,"output_tokens":700}}}` + "\n" +
		`{"type":"assistant","message":{"id":"m2","usage":{"input_tokens":1,"cache_read_input_tokens":120000,` +
		`"output_tokens":2000}}}` + "\n")
	check(t.title == "New" && t.context == 120001 && t.output == 2700, t.title, t.context, t.output)
	info := map[string]any{"name": "dev1", "status": "waiting", "waitingFor": "input needed", "cwd": home + "/src/a"}
	cl := newNode("claude", 0, claudeLabel(info, t, "eric"), "", 7, nil)
	check(cl.Label == "◆ dev1  New  eric  ctx 120k  out 3k" && cl.Where == "~/src/a", cl.Label)
	for _, c := range [][3]string{
		{"/usr/local/bin/node", "node /h/app/node_modules/.bin/vite --port 5201", "vite --port 5201"},
		{"/usr/bin/python3", "/usr/bin/python3 -u /x/tool/main.py run", "tool/main.py run"},
		{"/usr/bin/python3", "python3 -m http.server 8000", "http.server 8000"},
		{"/usr/sbin/cfprefsd", "/usr/sbin/cfprefsd agent", "agent"},
		{"/Applications/A B.app/Contents/MacOS/A B", "/Applications/A B.app/Contents/MacOS/A B -x", "-x"},
	} {
		check(commandLabel(c[0], c[1]) == c[2], c)
	}
	_, rootCwd := cwdLabel("/")
	tmpCwd, ok := cwdLabel("/tmp/w")
	check(!rootCwd && ok && tmpCwd == "/tmp/w")
	check(bundle(procs[101].Path) == "Google Chrome" && bundle("/usr/sbin/WindowServer") == "WindowServer")

	root := buildMemTree(z, mem, procs, roles, 1000000, "program")
	check(slices.Equal(names(root.Children), []string{"macOS", "Google Chrome", "WindowServer", "helper one", "launchd"}), names(root.Children))
	chrome := root.Children[1]
	grp := chrome.Children[0]
	check(chrome.Size == 1048576+1572864+2048 && grp.Kind == "group" && grp.Count == 2 && grp.title() == "Google Chrome Helper (Renderer) x2")
	check(chrome.Children[1].Kind == "proc" && chrome.Children[1].Pid == 100 && slices.Equal(sortedInts(chrome.pids()), []int{100, 101, 102}))
	check(exeName("-zsh") == "zsh" && bundle("-zsh") == "zsh" && bundle("/bin/zsh") == "zsh" && exeName("-") == "-")

	tprocs := parsePs(samplePs + sampleTerm)
	tmem := maps.Clone(mem)
	sum := 0.0
	for p := 200; p < 209; p++ {
		tmem[p] = float64(p)
		sum += float64(p)
	}
	tree := func(m map[int]float64, p map[int]Proc, view string) *Node {
		return buildMemTree(z, m, p, roles, 0, view)
	}
	prog := tree(tmem, tprocs, "program")
	byname := map[string]*Node{}
	for _, c := range prog.Children {
		byname[c.Name] = c
	}
	for _, want := range []string{"iTerm", "login", "zsh", "node", "sleep", "cat", "Google Chrome"} {
		check(byname[want] != nil, want)
	}
	check(slices.Equal(pidsOf(byname["node"].Children), []int{204, 203}) && slices.Equal(pidsOf(byname["login"].Children), []int{208, 201}))
	check(byname["iTerm"].Children[0].Pid == 200 && byname["zsh"].Children[0].Name == "zsh")

	ttree := tree(tmem, tprocs, "tree")
	tnames := names(ttree.Children)
	check(ttree.Info.View == "tree" && slices.Equal(tnames[:3], []string{"macOS", "Google Chrome", "WindowServer"}) && slices.Contains(tnames, "iTerm"), tnames)
	term := child(ttree, "iTerm")
	check(term.Pid == 200 && term.Size == sum && term.Self == 200)
	login := term.Children[0]
	check(login.Kind == "proc" && login.Pid == 201 && login.title() == "login" && login.Self == 201)
	check(login.Size == sum-200-208 && slices.Equal(pidsOf(term.Children), []int{201, 208}))
	zsh := login.Children[0]
	check(zsh.Pid == 202 && zsh.Name == "zsh" && slices.Equal(sortedInts(pidsOf(zsh.Children)), []int{203, 204}))
	nd := lastOf(findPid(zsh, 204))
	check(nd.title() == "node" && nd.Size == 204+206+207 && nd.Self == 204)
	kids := slices.SortedFunc(slices.Values(nd.Children), func(a, b *Node) int { return a.Pid - b.Pid })
	check(slices.Equal(pidsOf(kids), []int{206, 207}) && slices.Equal(titles(kids), []string{"sleep", "cat"}))
	check(slices.Equal(sortedInts(nd.pids()), []int{204, 206, 207}))
	check(rowLabel(nd, "mem") == "self 0.0 GB" && rowLabel(nd.Children[1], "mem") == "")
	var rs, six []*Node
	for i := range 10 {
		rs = append(rs, node("r", float64(i), i))
	}
	many := foldSameName(append(rs, node("gpu", 1, 99)))
	check(slices.Equal(titles(many), []string{"r", "r", "r", "r x7", "gpu"}), titles(many))
	check(slices.Equal(mapf(many, func(n *Node) float64 { return n.Size }), []float64{9, 8, 7, 21, 1}))
	check(many[3].Label == "rest of this name" && slices.Equal(sortedInts(many[3].pids()), []int{0, 1, 2, 3, 4, 5, 6}))
	for i := range 6 {
		six = append(six, node("r", 1, i))
	}
	check(slices.Equal(titles(foldSameName(six)), []string{"r", "r", "r", "r", "r", "r"}))
	gc := child(ttree, "Google Chrome")
	check(gc.Pid == 100 && len(slices.DeleteFunc(titles(gc.Children), func(s string) bool { return s != "Google Chrome Helper (Renderer)" })) == 2)

	focus := func(v *Nav, name string) { v.focusAt(slices.Index(names(v.list()), name)) }
	focusPid := func(v *Nav, pid int) { v.focusAt(slices.Index(pidsOf(v.list()), pid)) }
	chainIs := func(v *Nav, want ...string) bool { return slices.Equal(names(v.chain()), want) }
	tn := newNav(prog)
	focus(tn, "node")
	check(tn.zoomIn(nil) && tn.focused().Pid == 204)
	tn.switchRoot(ttree)
	check(tn.root.title() == "All memory > node x2" && len(tn.path) == 0 && tn.focused().Pid == 204, tn.root.title())
	tn.switchRoot(prog)
	check(chainIs(tn, "All memory", "node") && tn.focused().Pid == 204 && tn.zoomOut(nil))
	tn.switchRoot(ttree)
	check(len(tn.path) == 0 && tn.focused().Name == "iTerm")
	tn.switchRoot(prog)
	check(len(tn.path) == 0 && tn.focused().Name == "iTerm")
	focus(tn, "macOS")
	tn.switchRoot(ttree)
	check(len(tn.path) == 0 && tn.focused().Name == "macOS")
	tn.switchRoot(prog)
	focus(tn, "Google Chrome")
	check(tn.zoomIn(nil))
	tn.switchRoot(ttree)
	check(len(tn.path) == 0 && tn.root.title() == "All memory > Google Chrome x3")
	check(slices.Equal(pidsOf(tn.root.Children), []int{100}) && tn.focused().Pid == 101)

	sprocs := maps.Clone(tprocs)
	sprocs[209] = Proc{203, "/usr/local/bin/node"}
	tmem3 := maps.Clone(tmem)
	tmem3[203] = 9000
	sprog, stree := tree(tmem, sprocs, "program"), tree(tmem, sprocs, "tree")
	sn := newNav(sprog)
	focus(sn, "node")
	check(sn.zoomIn(nil) && slices.Equal(pidsOf(sn.list()), []int{204, 203, 209}))
	sn.move(2)
	sn.switchRoot(stree)
	check(sn.view() == "tree" && sn.root.title() == "All memory > node x3", sn.root.title())
	check(slices.Equal(sortedInts(pidsOf(sn.root.Children)), []int{203, 204}))
	check(slices.Equal(sortedInts(sn.root.pids()), []int{203, 204, 205, 206, 207, 209}) && sn.focused().Pid == 209)
	sn.setRoot(tree(tmem3, sprocs, "tree"))
	check(sn.root.title() == "All memory > node x3" && sn.root.Children[0].Pid == 203 && sn.focused().Pid == 209)
	sn.switchRoot(sprog)
	check(sn.view() == "program" && chainIs(sn, "All memory", "node") && sn.focused().Pid == 209 && sn.scope == nil)
	sn.switchRoot(stree)
	check(!sn.zoomOut(nil) && sn.view() == "tree")
	check(sn.zoomOut(sprog) && sn.view() == "program" && sn.focused().Pid == 209)

	cn := newNav(sprog)
	focus(cn, "zsh")
	check(cn.zoomIn(nil) && cn.focused().Pid == 202 && !cn.zoomIn(nil))
	check(cn.zoomIn(stree) && cn.view() == "tree")
	check(slices.Equal(titles(cn.chain()), []string{"All memory > zsh", "zsh"}) && cn.current().Pid == 202)
	check(slices.Equal(sortedInts(pidsOf(cn.list())), []int{203, 204, 205, 206, 207, 209}))
	cn.setRoot(tree(tmem3, sprocs, "tree"))
	check(cn.current().Pid == 202 && lastOf(cn.rows()[0]).Pid == 203)
	cn.setRoot(buildRateTree(cpuMode, map[int]float64{205: 9}, sprocs, roles, 1, 1800, 10, "", "tree"))
	check(slices.Equal(titles(cn.chain()), []string{"All CPU > zsh", "zsh"}) && cn.focused().Pid == 204)
	cn.setRoot(tree(tmem3, sprocs, "tree"))
	cn.focusAt(0)
	check(cn.zoomIn(stree) && cn.current().Pid == 203)
	check(cn.zoomOut(sprog) && cn.current().Pid == 202 && cn.view() == "tree" && cn.focused().Pid == 203)
	check(cn.zoomOut(sprog) && cn.view() == "program" && chainIs(cn, "All memory", "zsh") && cn.focused().Pid == 202)
	cn.zoomIn(stree)
	gone := maps.Clone(sprocs)
	delete(gone, 202)
	cn.setRoot(tree(tmem, gone, "tree"))
	check(len(cn.path) == 0 && cn.zoomOut(sprog) && cn.focused().Pid == 202)

	dn := newNav(stree)
	focusPid(dn, 200)
	check(dn.zoomIn(nil))
	focusPid(dn, 204)
	dn.switchRoot(sprog)
	check(chainIs(dn, "All memory", "node") && dn.focused().Pid == 204)
	dn.switchRoot(stree)
	check(dn.scope != nil && dn.focused().Pid == 204)
	dn = newNav(stree)
	focus(dn, "macOS")
	check(dn.zoomIn(nil))
	dn.switchRoot(sprog)
	check(len(dn.path) == 0 && dn.focused().Name == "macOS")
	kal := child(child(root.Children[0], "zones"), "kalloc")
	check(kal.Label == "general kernel allocations, by block size (16 7M, 32 4M, 128 2M)", kal.Label)
	check(slices.Equal(names(kal.Children), []string{"16 bytes", "32 bytes", "128 bytes"}))

	nav := newNav(root)
	check(nav.focused().Name == "macOS")
	nav.move(1)
	check(nav.focused().Name == "Google Chrome")
	nav.move(3)
	check(nav.focused().Name == "launchd")
	nav.move(-3)
	check(nav.focused().Name == "Google Chrome")
	check(nav.zoomIn(nil) && nav.focused().Name == "Google Chrome Helper (Renderer)")
	check(nav.zoomIn(nil) && nav.focused().Pid == 101)
	nav.move(1)
	check(nav.focused().Pid == 102 && !nav.zoomIn(nil))
	check(nav.zoomOut(nil) && nav.focused().Name == "Google Chrome Helper (Renderer)")
	nav.zoomIn(nil)
	nav.move(1)
	mem2 := maps.Clone(mem)
	mem2[103], mem2[102] = 5*1048576, 2*1048576
	nav.setRoot(buildMemTree(z, mem2, procs, roles, 1000000, "program"))
	check(chainIs(nav, "All memory", "Google Chrome", "Google Chrome Helper (Renderer)") && nav.focused().Pid == 102 && nav.focusRow() == 0)
	nav.zoomOut(nil)
	nav.zoomOut(nil)
	check(nav.focused().Name == "Google Chrome" && nav.focusRow() == 1, nav.focused().Name, nav.focusRow())
	procs3 := maps.Clone(procs)
	maps.DeleteFunc(procs3, func(pid int, _ Proc) bool { return pid >= 100 && pid <= 102 })
	nav.zoomIn(nil)
	nav.setRoot(buildMemTree(z, mem2, procs3, roles, 1000000, "program"))
	check(len(nav.chain()) == 1 && nav.focused() != nil)
	nav.filter = "window"
	check(slices.Equal(names(nav.list()), []string{"WindowServer", "WindowServer"}) && nav.expanded(nav.rows()[0]), names(nav.list()))
	nav.filter = "helper o"
	check(slices.Equal(names(nav.list()), []string{"helper one", "helper one"}) && slices.Equal(filteredPids(nav.focused(), "helper o"), []int{104}), names(nav.list()))
	nav = newNav(buildMemTree(z, mem2, procs3, roles, 1000000, "tree"))
	nav.setFilter("helper o")
	check(slices.Equal(names(nav.list()), []string{"WindowServer", "helper one"}), names(nav.list()))
	check(slices.Equal(filteredPids(nav.focused(), "helper o"), []int{104}))
	check(slices.Equal(sortedInts(filteredPids(nav.focused(), "window")), []int{103, 104}))
	nav.setFilter("")
	check(nav.focused().Name == "WindowServer")

	tv := newNav(ttree)
	check(len(tv.rows()) == len(ttree.Children))
	tv.setAll(true)
	rows := tv.rows()
	i := slices.Index(pidsOf(tv.list()), 200)
	check(slices.Equal(depths(rows[i:i+9]), [][2]int{{200, 0}, {201, 1}, {202, 2}, {204, 3}, {207, 4}, {206, 4}, {203, 3}, {205, 4}, {208, 1}}), depths(rows[i:i+9]))
	tv.focusAt(i + 3)
	check(tv.zoomIn(nil) && slices.Equal(titles(tv.chain()), []string{"All memory", "iTerm", "login", "zsh", "node"}))
	check(slices.Equal(depths(tv.rows()), [][2]int{{207, 0}, {206, 0}}))
	tv.move(1)
	check(tv.focused().Pid == 206 && !tv.zoomIn(nil))
	check(tv.zoomOut(nil) && tv.focused().Pid == 204 && tv.current().Pid == 202)
	check(slices.Equal(depths(tv.rows()), [][2]int{{204, 0}, {207, 1}, {206, 1}, {203, 0}, {205, 1}}))
	tv.move(2)
	check(tv.focused().Pid == 206 && tv.focusedTrail()[0].Pid == 204)
	tv.zoomOut(nil)
	tv.zoomOut(nil)
	tv.zoomOut(nil)
	check(len(tv.path) == 0 && tv.focused().Pid == 200)
	tv.focusAt(i + 5)
	check(tv.focused().Pid == 206)
	tmem2 := maps.Clone(tmem)
	tmem2[203] = 5000
	tv.setRoot(tree(tmem2, tprocs, "tree"))
	check(tv.focused().Pid == 206 && tv.focusRow() == i+7, tv.focusRow())
	tv.focusAt(i + 3)
	tv.zoomIn(nil)
	tv.setRoot(tree(tmem, tprocs, "tree"))
	check(tv.current().Pid == 203 && tv.focused().Pid == 205)
	tv.zoomOut(nil)
	tv.zoomOut(nil)
	tv.zoomOut(nil)
	check(tv.zoomOut(nil) && tv.focused().Pid == 200 && !tv.zoomOut(nil))
	tv.setFilter("207")
	filtered := mapf(tv.rows(), func(r []*Node) string { return fmt.Sprintf("%s/%d", lastOf(r).Name, len(r)-1) })
	check(slices.Equal(filtered, []string{"iTerm/0", "login/1", "zsh/2", "node/3", "cat/4"}), filtered)
	tv.focusAt(4)
	tv.setFilter("")
	check(tv.focused().Pid == 207 && tv.focusRow() == i+4)
	tv.switchRoot(prog)
	check(len(tv.path) == 0 && tv.focused().Name == "cat")
	tv.switchRoot(ttree)
	check(len(tv.path) == 0 && tv.focused().Name == "iTerm")
	var fold []*Node
	for k := range 8 {
		fold = append(fold, node("r", float64(k), 10+k, node("x", 0, 30+k)))
	}
	fr := newNode("All memory", 0, "", "root", noPid, []*Node{node("p", 1, 1, foldSameName(fold)...)})
	fr.Info = &Info{View: "tree"}
	fn := newNav(fr.sort())
	fn.setAll(true)
	check(slices.Equal(titles(fn.list()), []string{"p", "r x5", "r", "x", "r", "x", "r", "x"}), titles(fn.list()))
	fn.focusAt(1)
	check(fn.zoomIn(nil) && slices.Equal(sortedInts(pidsOf(fn.list())), []int{10, 11, 12, 13, 14, 30, 31, 32, 33, 34}))

	ctree := buildRateTree(cpuMode, map[int]float64{100: 50, 101: 150}, procs, roles, 25, 1800, 235, "", "tree")
	check(ctree.Children[0].Name == "Google Chrome" && ctree.Children[0].Size == 200)
	croot := buildRateTree(cpuMode, map[int]float64{100: 50, 101: 150, 103: 10}, procs, roles, 25, 1800, 235, "", "program")
	check(slices.Equal(names(croot.Children)[:2], []string{"Google Chrome", "macOS"}))
	check(croot.Children[1].Label == "kernel_task" && sizeText(croot.Children[1], "cpu") == "   25%")
	umac := child(buildRateTree(cpuMode, map[int]float64{}, procs, roles, 0, 1800, 0, "measuring", "program"), "macOS")
	check(sizeText(umac, "cpu") == "    ?%" && umac.Label == "kernel_task (measuring)")
	cs, cm := &Sampler{}, *cpuMode
	cm.capacity = 1000
	var crates []float64
	for _, c := range [][3]float64{{0, 0, 0}, {0.2, 0.1, 0.02}, {1.0, 0.5, 0.1}, {1.2, 0.7, 0.12}} {
		cur := &scanned{at: c[0], counters: map[string]map[int]float64{"cpu": {1: c[1], 0: c[2]}}}
		r, kernel, load, ok := rates(&cm, cs.push(cur), cur)
		crates = append(crates, r[1], kernel, load, map[bool]float64{true: 1}[ok])
	}
	check(slices.EqualFunc(crates, []float64{0, 0, 0, 0, 50, 10, 60, 1, 50, 10, 60, 1, 60, 10, 70, 1}, func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }), crates)
	others := withOthers(buildMemTree(z, mem, procs, roles, 0, "program"), 3044016+1048576+1572864+2048+307200+102400+500000)
	check(math.Abs(child(others, needsRoot).Size-500000) < 1e-6, names(others.Children))
	cothers := withOthers(buildRateTree(cpuMode, map[int]float64{100: 50, 101: 150}, procs, roles, 0, 1800, 260, "needs root", "program"), 260)
	check(child(cothers, needsRoot).Size == 60 && child(cothers, "macOS").Label == "kernel_task (needs root)")
	check(len(withOthers(node("All", 10, noPid, node("a", 10, 1)), 5).Children) == 1)
	check(croot.Children[0].Size == 200 && croot.Info.Idle == 1565)
	check(fmtSize(153.4, "cpu") == "  153%" && fmtSize(4.3*1048576, "mem") == "  4.3 GB")
	r0 := &scanned{at: 10, counters: map[string]map[int]float64{"read": {0: 0, 100: 0}, "write": {0: 0, 100: 0}, "energy": {0: 1, 100: 2}, "gpu": {100: 3, 103: 1}}}
	r1 := &scanned{at: 10.5, counters: map[string]map[int]float64{"read": {0: 512, 100: 1048576}, "write": {0: 0, 100: 524288}, "energy": {0: 1.5, 100: 3.5}, "gpu": {100: 3.25, 103: 0.5}}}
	var got []float64
	for _, m := range []string{"disk", "energy", "gpu"} {
		r, kernel, load, ok := rates(modeNamed(m), r0, r1)
		got = append(got, r[100], r[103], kernel, load, map[bool]float64{true: 1}[ok])
	}
	check(slices.Equal(got, []float64{3145728, 0, 1024, 3146752, 1, 3, 0, 1, 4, 1, 50, 0, 0, 50, 1}), got)
	disk, _, _, _ := rates(modeNamed("disk"), r0, r1)
	check(splitLabels(modeNamed("disk"), r0, r1, disk, nil)[100] == "read 2.0 MB/s  write 1.0 MB/s")
	check(splitLabels(modeNamed("disk"), r0, r1, disk, map[int]string{100: "tab"})[100] == "read 2.0 MB/s  write 1.0 MB/s  tab")
	check(fmtSize(3145728, "disk") == "  3.0 MB/s" && fmtSize(512, "disk") == "  0.5 KB/s" && fmtSize(2e9, "disk") == "  1.9 GB/s")
	check(fmtSize(3, "energy") == " 3.00 W" && fmtSize(50, "gpu") == " 50.0%")
	groot := buildRateTree(modeNamed("gpu"), map[int]float64{100: 50}, procs, roles, 0, 100, 50, "", "program")
	check(groot.Name == "All GPU" && !slices.Contains(names(groot.Children), macOS) && groot.Info.Idle == 50 && child(groot, "Google Chrome").Size == 50)
	_, _, glegend := viewBarParts(groot, groot.Children, Colors{}, true, maxSegments, "")
	check(lastOf(glegend).text == "░ idle")
	eroot := buildRateTree(modeNamed("energy"), map[int]float64{100: 4}, procs, roles, 1, 0, 5, "measuring", "program")
	check(eroot.Info.Total == 5 && eroot.Info.Idle == 0 && sizeText(child(eroot, macOS), "energy") == "    ? W")
	_, _, elegend := viewBarParts(eroot, eroot.Children, Colors{}, true, maxSegments, "")
	check(!slices.ContainsFunc(elegend, func(p part) bool { return p.text == "░ idle" }))
	check(sizeText(&Node{Unknown: true}, "disk") == "    ? KB/s" && sizeText(&Node{Unknown: true}, "mem") == "    ? GB")
	parts, total, _ := viewBarParts(root, root.Children, Colors{}, true, maxSegments, "")
	check(total == 23887760 && lastOf(parts).text == "░")
	check(slices.Equal(barSegments([]part{{1, 1, "a"}, {1, 2, "b"}, {2, 3, "c"}}, 4, 8), []int{2, 2, 4}))
	ptree := node("All memory", 3, noPid, node("zsh", 3, 1, node("ls", 1, 2)), node("zsh", 1, 5))
	pprog := node("All memory", 3, noPid, node("zsh", 2, 1), node("ls", 1, 5))
	pprog.Info, ptree.Info = &Info{View: "program"}, &Info{View: "tree"}
	pn := newNav(pprog)
	pn.focusAt(1)
	check(!pn.zoomIn(ptree) && pn.root == pprog && len(pn.path) == 0)
	pn.focusAt(0)
	check(pn.zoomIn(ptree) && pn.view() == "tree" && crumbs(pn.chain()[1:]) == "zsh 1")
	x3 := node("x", 0, noPid)
	x3.Count = 3
	check(x3.crumb() == "x x3" && node("claude", 0, 5310).crumb() == "claude 5310")
	en := newNav(prog)
	focus(en, "Google Chrome")
	n0 := len(en.rows())
	check(!en.expanded(en.focusedTrail()) && en.expand() && !en.expand() && len(en.rows()) > n0)
	en.move(1)
	f := en.focused().step()
	en.setRoot(tree(tmem2, tprocs, "program"))
	check(en.focused().step() == f && len(en.focusedTrail()) == 2 && len(en.rows()) > n0)
	check(en.collapse() && en.focused().Name == "Google Chrome" && en.collapse() && len(en.rows()) == n0 && !en.collapse())
	tc := newNav(ttree)
	top := len(tc.rows())
	tc.setAll(true)
	focusPid(tc, 207)
	tc.setAll(false)
	check(len(tc.rows()) == top && tc.focused().Name == "iTerm")
	flat := func(sizes map[int]float64) *Node {
		r := node("All memory", 0, noPid)
		for pid, sz := range sizes {
			r.Children = append(r.Children, node(fmt.Sprint("p", pid), sz, pid))
		}
		r.Info = &Info{View: "program", Mode: "mem"}
		return r.sort()
	}
	sizes := map[int]float64{}
	for pid := range 20 {
		sizes[pid+10] = float64(100 - pid)
	}
	cv := newNav(flat(sizes))
	cv.height = 5
	cv.move(3)
	check(cv.cursor == 3 && cv.top == 0 && cv.focused().Pid == 13)
	cv.move(1)
	check(cv.cursor == 4 && cv.top == 0)
	cv.move(1)
	check(cv.cursor == 5 && cv.top == 1 && cv.focused().Pid == 15)
	cv.move(-4)
	check(cv.cursor == 1 && cv.top == 1 && cv.focused().Pid == 11)
	sizes[11] = 1
	cv.setRoot(flat(sizes))
	check(cv.focused().Pid == 11 && cv.cursor == 1 && cv.top == 1 && cv.focusRow() == 19 && cv.focusRow() >= cv.top+cv.height)
	check(slices.IsSortedFunc(cv.list(), func(a, b *Node) int { return cmp.Compare(b.Size, a.Size) }))
	pids, what, _ := cv.killTarget()
	check(slices.Equal(pids, []int{11}) && what == "p11 (pid 11)", pids, what)
	cv.move(1)
	check(cv.cursor == 2 && cv.focused().Pid == 13 && cv.top == 1)
	target := cv.focus
	delete(sizes, 13)
	cv.setRoot(flat(sizes))
	check(!cv.holds(target) && cv.gone == "p13 13" && cv.cursor == 2 && cv.focused().Pid == 14, cv.gone)
	cv.gone = ""
	sizes[30] = 1000
	cv.setRoot(flat(sizes))
	check(cv.holds(cv.focus) && cv.focused().Pid == 14 && cv.focusRow() == 3 && cv.cursor == 2 && cv.gone == "")
	cv.syncCursor()
	check(cv.cursor == 3 && cv.focused().Pid == 14)
	fmt.Println("selftest ok")
}
