package main

import "cmp"

const (
	maxSegments                      = 12
	otherColor, restColor, freeColor = 250, 244, 240
)

var (
	fixedColors = map[string]int{macOS: 33, "Google Chrome": 214}
	palette     = []int{39, 208, 41, 199, 226, 141, 51, 203, 118, 165, 190, 45, 202, 99, 154, 219, 75, 220}
)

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
		switch {
		case rest <= total*0.01:
		case n.HasSelf:
			legend = append(legend, part{0, restColor, "▒ self"})
		default:
			legend = append(legend, part{0, restColor, "▒ not itemized"})
		}
	}
	return parts, total, legend
}
