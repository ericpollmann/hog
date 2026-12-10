package main

import (
	"maps"
	"slices"
	"testing"
)

func TestZprint(t *testing.T) {
	z := sampleZprint()
	check(t, maps.Equal(z.T, map[string]int{"VM_KERN_COUNT_MANAGED": 23887760, "VM_KERN_COUNT_WIRED": 3044016, "VM_KERN_COUNT_WIRED_BOOT": 592816}), z.T)
	check(t, maps.Equal(z.W, map[string]int{"VM_KERN_COUNT_BOOT_STOLEN": 961424, "zones": 15544, "com.apple.iokit.IOSurface": 160, "audio_active": 86640}), z.W)
	check(t, maps.Equal(z.ZN, map[string]int{"vm.objects": 900, "maps": 300, "kalloc": 7152 + 1000 + 4144 + 2048}), z.ZN)
	check(t, maps.Equal(z.KS, map[string]int{"16": 8152, "32": 4144, "128": 2048}), z.KS)

	unpriv := zprintFrom(mapf(sampleZones, func(z MemZone) MemZone { return MemZone{z.Name, 0} }), sampleSites)
	check(t, len(unpriv.ZN) == 0 && len(unpriv.KS) == 0 && unpriv.W["zones"] == 1093408, unpriv.W)

	kalloc := child(child(macosMemNode(z), "zones"), "kalloc")
	check(t, kalloc.Label == "general kernel allocations, by block size (16 7M, 32 4M, 128 2M)", kalloc.Label)
}

func TestProgramView(t *testing.T) {
	root := memTree(desktopMem, desktopProcs, "program")
	check(t, slices.Equal(names(root.Children), []string{"macOS", "Google Chrome", "WindowServer", "helper one", "launchd"}), names(root.Children))
	chrome := root.Children[1]
	helpers := chrome.Children[0]
	check(t, chrome.Size == 1048576+1572864+2048 && helpers.Kind == "group" && helpers.title() == "Google Chrome Helper (Renderer) x2", helpers.title())
	check(t, chrome.Children[1].Pid == 100 && slices.Equal(sortedInts(chrome.pids()), []int{100, 101, 102}))

	byName := map[string]*Node{}
	for _, c := range memTree(terminalMem(), allProcs(), "program").Children {
		byName[c.Name] = c
	}
	check(t, slices.Equal(pidsOf(byName["node"].Children), []int{204, 203}) && slices.Equal(pidsOf(byName["login"].Children), []int{208, 201}))
	check(t, byName["iTerm"].Children[0].Pid == 200 && byName["zsh"].Children[0].Name == "zsh")
}

func TestTreeView(t *testing.T) {
	mem := terminalMem()
	sum := 0.0
	for p := 200; p < 209; p++ {
		sum += mem[p]
	}
	tree := memTree(mem, allProcs(), "tree")
	check(t, slices.Equal(names(tree.Children)[:3], []string{"macOS", "Google Chrome", "WindowServer"}), names(tree.Children))
	term := child(tree, "iTerm")
	check(t, term.Pid == 200 && term.Size == sum && term.Self == 200)
	login := term.Children[0]
	check(t, login.Pid == 201 && login.Size == sum-200-208 && slices.Equal(pidsOf(term.Children), []int{201, 208}))
	zsh := login.Children[0]
	check(t, zsh.Name == "zsh" && slices.Equal(sortedInts(pidsOf(zsh.Children)), []int{203, 204}))
	node := lastOf(findPid(zsh, 204))
	check(t, node.Size == 204+206+207 && node.Self == 204 && slices.Equal(sortedInts(node.pids()), []int{204, 206, 207}))
	check(t, rowLabel(node, "mem") == "self 0.0 GB" && rowLabel(node.Children[1], "mem") == "")
}

func TestFoldSameName(t *testing.T) {
	var many, six []*Node
	for i := range 10 {
		many = append(many, node("r", float64(i), i))
	}
	folded := foldSameName(append(many, node("gpu", 1, 99)))
	check(t, slices.Equal(titles(folded), []string{"r", "r", "r", "r x7", "gpu"}), titles(folded))
	check(t, slices.Equal(mapf(folded, func(n *Node) float64 { return n.Size }), []float64{9, 8, 7, 21, 1}))
	check(t, folded[3].Label == restLabel && slices.Equal(sortedInts(folded[3].pids()), []int{0, 1, 2, 3, 4, 5, 6}))
	for i := range 6 {
		six = append(six, node("r", 1, i))
	}
	check(t, len(foldSameName(six)) == 6)
}
