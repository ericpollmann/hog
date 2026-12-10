package main

import (
	"math"
	"slices"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestCPURatesOverWindow(t *testing.T) {
	s, m := &Sampler{}, *modeNamed("cpu")
	m.capacity = 1000
	var got []float64
	for _, c := range [][3]float64{{0, 0, 0}, {0.2, 0.1, 0.02}, {1.0, 0.5, 0.1}, {1.2, 0.7, 0.12}} {
		cur := &scanned{at: c[0], counters: map[string]map[int]float64{"cpu": {1: c[1], 0: c[2]}}}
		r, kernel, load, ok := rates(&m, s.push(cur), cur)
		got = append(got, r[1], kernel, load)
		check(t, ok == (c[0] > 0), c)
	}
	check(t, slices.EqualFunc(got, []float64{0, 0, 0, 50, 10, 60, 50, 10, 60, 60, 10, 70}, near), got)
}

func TestCounterRates(t *testing.T) {
	r0 := &scanned{at: 10, counters: map[string]map[int]float64{"read": {0: 0, 100: 0}, "write": {0: 0, 100: 0}, "energy": {0: 1, 100: 2}, "gpu": {100: 3, 103: 1}}}
	r1 := &scanned{at: 10.5, counters: map[string]map[int]float64{"read": {0: 512, 100: 1048576}, "write": {0: 0, 100: 524288}, "energy": {0: 1.5, 100: 3.5}, "gpu": {100: 3.25, 103: 0.5}}}
	var got []float64
	for _, m := range []string{"disk", "energy", "gpu"} {
		r, kernel, load, _ := rates(modeNamed(m), r0, r1)
		got = append(got, r[100], r[103], kernel, load)
	}
	check(t, slices.Equal(got, []float64{3145728, 0, 1024, 3146752, 3, 0, 1, 4, 50, 0, 0, 50}), got)
	disk, _, _, _ := rates(modeNamed("disk"), r0, r1)
	labels := splitLabels(modeNamed("disk"), r0, r1, disk, map[int]string{100: "tab"})
	check(t, labels[100] == "read 2.0 MB/s  write 1.0 MB/s  tab", labels[100])
}

func TestRateTree(t *testing.T) {
	cpu := modeNamed("cpu")
	root := buildRateTree(cpu, map[int]float64{100: 50, 101: 150, 103: 10}, desktopProcs, nil, 25, 1800, 235, "", "program")
	check(t, slices.Equal(names(root.Children)[:2], []string{"Google Chrome", "macOS"}) && root.Children[0].Size == 200)
	check(t, root.Children[1].Label == "kernel_task" && root.Info.Idle == 1565)

	measuring := child(buildRateTree(cpu, nil, desktopProcs, nil, 0, 1800, 0, "measuring", "program"), macOS)
	check(t, sizeText(measuring, "cpu") == "    ?%" && measuring.Label == "kernel_task (measuring)")

	gpu := buildRateTree(modeNamed("gpu"), map[int]float64{100: 50}, desktopProcs, nil, 0, 100, 50, "", "program")
	check(t, !slices.Contains(names(gpu.Children), macOS) && gpu.Info.Idle == 50)
	_, _, legend := viewBarParts(gpu, gpu.Children, Colors{}, true, maxSegments, "")
	check(t, lastOf(legend).text == "░ idle")

	energy := buildRateTree(modeNamed("energy"), map[int]float64{100: 4}, desktopProcs, nil, 1, 0, 5, "", "program")
	_, _, legend = viewBarParts(energy, energy.Children, Colors{}, true, maxSegments, "")
	check(t, energy.Info.Total == 5 && energy.Info.Idle == 0 && !slices.ContainsFunc(legend, func(p part) bool { return p.text == "░ idle" }))
}

func TestWithOthers(t *testing.T) {
	mem := memTree(desktopMem, desktopProcs, "program")
	withOthers(mem, sumSize(mem.Children)+500000)
	check(t, near(child(mem, needsRoot).Size, 500000), names(mem.Children))

	cpu := withOthers(buildRateTree(modeNamed("cpu"), map[int]float64{100: 50, 101: 150}, desktopProcs, nil, 0, 1800, 260, "needs root", "program"), 260)
	check(t, child(cpu, needsRoot).Size == 60)

	check(t, len(withOthers(node("All", 10, noPid, node("a", 10, 1)), 5).Children) == 1)
}
