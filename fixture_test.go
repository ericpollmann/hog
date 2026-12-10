package main

import (
	"maps"
	"slices"
	"testing"
)

const (
	chromeApp = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	renderer  = "/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)"
)

var (
	sampleZones = []MemZone{{"vm.objects", 900 << 10}, {"maps", 300 << 10}, {"data.kalloc.16", 7152 << 10}, {"kalloc.type1.16", 1000 << 10},
		{"data.kalloc.32", 4144 << 10}, {"data.kalloc.128", 2048 << 10}, {"empty", 0}}
	sampleSites = []MemSite{{0x403, 0, 23887760 << 10, "VM_KERN_COUNT_MANAGED"}, {0x403, 2, 3044016 << 10, "VM_KERN_COUNT_WIRED"},
		{0x403, 9, 592816 << 10, "VM_KERN_COUNT_WIRED_BOOT"}, {0x503, 10, 961424 << 10, "VM_KERN_COUNT_BOOT_STOLEN"},
		{0x600, 12, 1093408 << 10, "VM_KERN_MEMORY_ZONE"}, {0x101, 37, 160 << 10, ""}, {0x102, 0xfffffe0001234000, 86640 << 10, ""},
		{0x500, 0, 0, "com.apple.DMA.idle"}}
	desktopProcs = map[int]Proc{
		1: {0, "/sbin/launchd"}, 100: {1, chromeApp}, 101: {100, renderer}, 102: {100, renderer},
		103: {1, "/usr/sbin/WindowServer"}, 104: {103, "/usr/libexec/helper one"},
	}
	terminalProcs = map[int]Proc{
		200: {1, "/Applications/iTerm.app/Contents/MacOS/iTerm2"}, 201: {200, "/usr/bin/login"}, 202: {201, "-zsh"},
		203: {202, "/usr/local/bin/node"}, 204: {202, "/usr/local/bin/node"}, 205: {203, "/bin/sleep"},
		206: {204, "/bin/sleep"}, 207: {204, "/bin/cat"}, 208: {200, "/usr/bin/login"},
	}
	desktopMem = map[int]float64{100: 1048576, 101: 1572864, 102: 2048, 103: 307200, 104: 102400}
)

func check(t *testing.T, ok bool, got ...any) {
	t.Helper()
	if !ok {
		t.Fatal(got...)
	}
}

func sampleZprint() Zprint {
	kmods, symbols = map[uint64]string{37: "com.apple.iokit.IOSurface"}, map[uint64]string{0xfffffe0001234000: "audio_active"}
	return zprintFrom(sampleZones, resolveSites(slices.Clone(sampleSites)))
}

func allProcs() map[int]Proc {
	p := maps.Clone(desktopProcs)
	maps.Copy(p, terminalProcs)
	return p
}

func terminalMem() map[int]float64 {
	m := maps.Clone(desktopMem)
	for p := 200; p < 209; p++ {
		m[p] = float64(p)
	}
	return m
}

func memTree(mem map[int]float64, procs map[int]Proc, view string) *Node {
	return buildMemTree(sampleZprint(), mem, procs, nil, 1000000, view)
}

func node(name string, size float64, pid int, children ...*Node) *Node {
	return newNode(name, size, "", "", pid, children)
}

func names(nodes []*Node) []string  { return mapf(nodes, func(n *Node) string { return n.Name }) }
func titles(nodes []*Node) []string { return mapf(nodes, (*Node).title) }
func pidsOf(nodes []*Node) []int    { return mapf(nodes, func(n *Node) int { return n.Pid }) }
func sortedInts(s []int) []int      { return slices.Sorted(slices.Values(s)) }

func child(n *Node, name string) *Node {
	return n.Children[slices.IndexFunc(n.Children, func(c *Node) bool { return c.Name == name })]
}
