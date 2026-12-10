package main

import (
	"fmt"
	"maps"
	"math"
	"runtime"
	"slices"
	"strings"
)

const cpuWindow = 1.1

type rateMode struct {
	name, title     string
	counters        []string
	scale, capacity float64
	ticks, kernel   bool
	allProcs        bool
	format          func(float64) string
}

var rateModes = []*rateMode{
	{name: "cpu", title: "CPU", counters: []string{"cpu"}, scale: 100, capacity: float64(runtime.NumCPU()) * 100, ticks: true, kernel: true,
		format: func(v float64) string { return fmt.Sprintf("%5d%%", int(math.RoundToEven(v))) }},
	{name: "disk", title: "disk I/O", counters: []string{"read", "write"}, scale: 1, kernel: true, format: fmtByteRate},
	{name: "energy", title: "energy", counters: []string{"energy"}, scale: 1, kernel: true,
		format: func(v float64) string { return fmt.Sprintf("%5.2f W", v) }},
	{name: "gpu", title: "GPU", counters: []string{"gpu"}, scale: 100, capacity: 100, allProcs: true,
		format: func(v float64) string { return fmt.Sprintf("%5.1f%%", v) }},
}

func modeNamed(name string) *rateMode {
	if i := slices.IndexFunc(rateModes, func(m *rateMode) bool { return m.name == name }); i >= 0 {
		return rateModes[i]
	}
	return nil
}

func fmtByteRate(v float64) string {
	u := 0
	for v /= 1024; v >= 999.95 && u < 2; u++ {
		v /= 1024
	}
	return fmt.Sprintf("%5.1f %cB/s", v, "KMG"[u])
}

type Sampler struct {
	ring  []*scanned
	roles map[int]string
}

func (s *Sampler) push(cur *scanned) *scanned {
	s.ring = append(s.ring, cur)
	for len(s.ring) > 1 && cur.at-s.ring[0].at > cpuWindow {
		s.ring = s.ring[1:]
	}
	return s.ring[0]
}

func rates(m *rateMode, prev, cur *scanned) (rates map[int]float64, kernel, load float64, ok bool) {
	rates = map[int]float64{}
	if prev == cur {
		return rates, 0, 0, false
	}
	dt, procsum := max(cur.at-prev.at, 1e-3), 0.0
	for _, c := range m.counters {
		for pid, t := range cur.counters[c] {
			if p, ok := prev.counters[c][pid]; ok {
				rates[pid] += max(t-p, 0) / dt * m.scale
			}
		}
	}
	kernel = rates[0]
	delete(rates, 0)
	for _, r := range rates {
		procsum += r
	}
	load = procsum
	if m.ticks && prev.busy+prev.idle > 0 && cur.busy >= prev.busy && cur.idle >= prev.idle {
		db, di := float64(cur.busy-prev.busy), float64(cur.idle-prev.idle)
		load = db / max(db+di, 1) * m.capacity
	}
	return rates, kernel, max(load, procsum+kernel), true
}

func splitLabels(m *rateMode, prev, cur *scanned, total map[int]float64, roles map[int]string) map[int]string {
	if len(m.counters) < 2 {
		return roles
	}
	parts := mapf(m.counters, func(c string) map[int]float64 {
		r, _, _, _ := rates(&rateMode{counters: []string{c}, scale: m.scale}, prev, cur)
		return r
	})
	out := maps.Clone(roles)
	if out == nil {
		out = map[int]string{}
	}
	for pid, r := range total {
		if r > 0 {
			split := make([]string, len(m.counters))
			for i, c := range m.counters {
				split[i] = c + " " + strings.TrimSpace(m.format(parts[i][pid]))
			}
			out[pid] = strings.Join(slices.DeleteFunc(append(split, roles[pid]), func(s string) bool { return s == "" }), "  ")
		}
	}
	return out
}

func (s *Sampler) sample(cur *scanned, m *rateMode) map[string]*Node {
	prev := s.push(cur)
	if m == nil {
		return nil
	}
	rs, kernel, load, ok := rates(m, prev, cur)
	note := map[bool]string{false: "measuring", true: ""}[ok]
	if ok && reduced {
		note = "needs root"
	}
	procs := cur.procs
	if m.allProcs {
		procs = cur.all
	}
	labels, out := splitLabels(m, prev, cur, rs, s.roles), map[string]*Node{}
	for _, v := range []string{"program", "tree"} {
		out[v] = buildRateTree(m, rs, procs, labels, kernel, m.capacity, load, note, v)
		if ok && reduced && !m.allProcs {
			withOthers(out[v], load)
		}
	}
	return out
}
