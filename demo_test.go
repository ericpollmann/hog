//go:build demo

package main

import (
	"bufio"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	demoRows, demoCols = 30, 100
	demoListTop        = 6
	demoUser           = "/Users/eric"
	chromeDir          = "/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/"
	chromeHelper       = chromeDir + "Google Chrome Helper.app/Contents/MacOS/Google Chrome Helper"
	chromeRenderer     = chromeDir + "Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)"
	slackRenderer      = "/Applications/Slack.app/Contents/Frameworks/Slack Helper (Renderer).app/Contents/MacOS/Slack Helper (Renderer)"
	codeHelper         = "/Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper.app/Contents/MacOS/Code Helper"
	codeRenderer       = "/Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper (Renderer).app/Contents/MacOS/Code Helper (Renderer)"
)

type demoProc struct {
	pid, ppid          int
	path, args, cwd    string
	mb, cpu, kbs, watt float64
	gpu                float64
}

var demoProcs = []demoProc{
	{1, 0, "/sbin/launchd", "", "", 14, 0.3, 0, 0.01, 0},
	{153, 1, "/System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer", "-daemon", "", 350, 9.5, 12, 0.9, 18},
	{318, 1, "/usr/libexec/mds_stores", "", "", 120, 2.1, 2400, 0.12, 0},
	{402, 1, "/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder", "", "", 110, 0.4, 3, 0.02, 0},
	{405, 1, "/System/Library/CoreServices/Dock.app/Contents/MacOS/Dock", "", "", 95, 0.2, 0, 0.01, 0.4},
	{1204, 1, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "", "", 610, 4.2, 180, 0.35, 0},
	{1211, 1204, chromeHelper, "--type=gpu-process --gpu-preferences=UAAAAAAAAAAg", "", 900, 7.4, 20, 0.8, 21},
	{1212, 1204, chromeHelper, "--type=utility --utility-sub-type=network.mojom.NetworkService", "", 115, 1.3, 640, 0.08, 0},
	{1213, 1204, chromeHelper, "--type=utility --utility-sub-type=storage.mojom.StorageService", "", 48, 0.2, 520, 0.02, 0},
	{1218, 1204, chromeHelper, "--type=utility --utility-sub-type=audio.mojom.AudioService", "", 36, 0.6, 0, 0.05, 0},
	{1230, 1204, chromeRenderer, "--type=renderer --extension-process --renderer-client-id=7", "", 164, 0.5, 0, 0.03, 0},
	{1236, 1204, chromeRenderer, "--type=renderer --renderer-client-id=12", "", 1700, 34, 30, 1.6, 6},
	{1241, 1204, chromeRenderer, "--type=renderer --renderer-client-id=15", "", 900, 2.8, 0, 0.21, 1.2},
	{1247, 1204, chromeRenderer, "--type=renderer --renderer-client-id=19", "", 600, 0.9, 0, 0.07, 0},
	{1252, 1204, chromeRenderer, "--type=renderer --renderer-client-id=22", "", 296, 0.3, 0, 0.02, 0},
	{1258, 1204, chromeRenderer, "--type=renderer --renderer-client-id=26", "", 214, 0.1, 0, 0.01, 0},
	{1263, 1204, chromeRenderer, "--type=renderer --renderer-client-id=31", "", 176, 6.1, 0, 0.48, 3.5},
	{1406, 1, "/Applications/Safari.app/Contents/MacOS/Safari", "", "", 180, 0.8, 4, 0.06, 0},
	{1511, 1, "/Applications/Slack.app/Contents/MacOS/Slack", "", "", 150, 0.9, 6, 0.08, 0},
	{1520, 1511, slackRenderer, "--type=renderer --renderer-client-id=4", "", 200, 3.2, 0, 0.26, 0.8},
	{1602, 1, "/Applications/Visual Studio Code.app/Contents/MacOS/Electron", "", "", 150, 1.1, 2, 0.09, 0},
	{1611, 1602, codeRenderer, "--type=renderer --renderer-client-id=5", "", 250, 4.4, 0, 0.38, 1.1},
	{1618, 1602, codeHelper, "--type=utility --utility-sub-type=node.mojom.NodeService", demoUser + "/src/website", 180, 2.6, 85, 0.2, 0},
	{1624, 1602, codeHelper, "--type=utility --utility-sub-type=node.mojom.NodeService", demoUser + "/src/api", 120, 0.7, 12, 0.05, 0},
	{1702, 1, "/Applications/Spotify.app/Contents/MacOS/Spotify", "", "", 180, 1.4, 40, 0.15, 0.6},
	{1810, 1, "/Applications/iTerm.app/Contents/MacOS/iTerm2", "", "", 150, 1.8, 1, 0.14, 2.2},
	{1821, 1810, "/usr/bin/login", "-pfl eric /bin/zsh", "", 4, 0, 0, 0, 0},
	{1822, 1821, "-zsh", "", demoUser + "/src/website", 6, 0, 0, 0, 0},
	{1840, 1822, "claude", "", demoUser + "/src/website", 220, 12, 25, 0.4, 0},
	{2101, 1840, "/bin/zsh", "-c -l eval 'npm run dev'", demoUser + "/src/website", 5, 0, 0, 0, 0},
	{2102, 2101, "node", "/usr/local/bin/npm run dev", demoUser + "/src/website", 70, 0.4, 0, 0.02, 0},
	{2103, 2102, "node", demoUser + "/src/website" + "/node_modules/.bin/vite --port 5173", demoUser + "/src/website", 240, 6.5, 160, 0.3, 0},
	{2104, 2103, demoUser + "/src/website" + "/node_modules/@esbuild/darwin-arm64/bin/esbuild", "--service=0.21.5 --ping", demoUser + "/src/website", 45, 2.2, 30, 0.1, 0},
	{2110, 1840, "node", demoUser + "/src/website" + "/node_modules/.bin/mcp-server-filesystem " + demoUser + "/src/website", demoUser + "/src/website", 85, 0.3, 2, 0.01, 0},
	{2120, 1840, "/bin/zsh", "-c -l eval 'npx playwright test'", demoUser + "/src/website", 5, 0, 0, 0, 0},
	{2121, 2120, "node", demoUser + "/src/website" + "/node_modules/.bin/playwright test", demoUser + "/src/website", 110, 4.5, 60, 0.3, 0},
	{2122, 2121, demoUser + "/Library/Caches/ms-playwright/chromium_headless_shell-1155/chrome-mac/headless_shell", "--headless --remote-debugging-pipe", demoUser + "/src/website", 80, 2.1, 20, 0.15, 0},
	{2123, 2122, demoUser + "/Library/Caches/ms-playwright/chromium_headless_shell-1155/chrome-mac/headless_shell", "--type=gpu-process", demoUser + "/src/website", 90, 3.8, 0, 0.3, 4},
	{2124, 2122, demoUser + "/Library/Caches/ms-playwright/chromium_headless_shell-1155/chrome-mac/headless_shell", "--type=utility --utility-sub-type=network.mojom.NetworkService", demoUser + "/src/website", 45, 0.9, 120, 0.05, 0},
	{2125, 2122, demoUser + "/Library/Caches/ms-playwright/chromium_headless_shell-1155/chrome-mac/headless_shell", "--type=renderer --renderer-client-id=5", demoUser + "/src/website", 200, 16, 0, 1.1, 0},
	{2126, 2122, demoUser + "/Library/Caches/ms-playwright/chromium_headless_shell-1155/chrome-mac/headless_shell", "--type=renderer --renderer-client-id=6", demoUser + "/src/website", 120, 5.5, 0, 0.4, 0},
	{1831, 1810, "/usr/bin/login", "-pfl eric /bin/zsh", "", 4, 0, 0, 0, 0},
	{1832, 1831, "-zsh", "", demoUser + "/src/api", 6, 0, 0, 0, 0},
	{1866, 1832, "claude", "", demoUser + "/src/api", 180, 30, 8, 0.3, 0},
	{2201, 1866, "/bin/zsh", "-c -l eval 'go test ./...'", demoUser + "/src/api", 5, 0, 0, 0, 0},
	{2202, 2201, "go", "test ./...", demoUser + "/src/api", 80, 11.5, 300, 0.9, 0},
	{2205, 2202, "/var/folders/k2/T/go-build2931/b001/search.test", "-test.paniconexit0 -test.timeout=10m0s", demoUser + "/src/api" + "/search", 95, 138, 40, 6.2, 0},
	{2206, 2202, "/var/folders/k2/T/go-build2931/b014/store.test", "-test.paniconexit0 -test.timeout=10m0s", demoUser + "/src/api" + "/store", 60, 18, 900, 2.1, 0},
	{2207, 2202, "/var/folders/k2/T/go-build2931/b022/auth.test", "-test.paniconexit0 -test.timeout=10m0s", demoUser + "/src/api" + "/auth", 70, 24, 10, 2.8, 0},
	{2208, 2202, "/var/folders/k2/T/go-build2931/b031/httpapi.test", "-test.paniconexit0 -test.timeout=10m0s", demoUser + "/src/api" + "/httpapi", 55, 8, 5, 0.4, 0},
	{2210, 1866, "/opt/homebrew/bin/gopls", "serve", demoUser + "/src/api", 150, 3, 20, 0.2, 0},
	{1877, 1832, "node", demoUser + "/src/api" + "/server.js", demoUser + "/src/api", 100, 1.6, 45, 0.12, 0},
	{1841, 1810, "/usr/bin/login", "-pfl eric /bin/zsh", "", 4, 0, 0, 0, 0},
	{1842, 1841, "-zsh", "", demoUser + "/src/data-tools", 6, 0, 0, 0, 0},
	{1885, 1842, "claude", "", demoUser + "/src/data-tools", 150, 0.4, 2, 0.03, 0},
	{1890, 1, "/usr/local/bin/postgres", "-D /usr/local/var/postgres", "/usr/local/var/postgres", 90, 0.8, 900, 0.07, 0},
}

func demoClaude() map[int]string {
	return map[int]string{
		1840: claudeLabel(map[string]any{"status": "busy", "cwd": demoUser + "/src/website"},
			&Transcript{title: "Fix login form validation", context: 61400, output: 18200}, ""),
		1866: claudeLabel(map[string]any{"status": "busy", "cwd": demoUser + "/src/api"},
			&Transcript{title: "Add pagination to search API", context: 104600, output: 41300}, ""),
		1885: claudeLabel(map[string]any{"status": "waiting", "waitingFor": "permission", "cwd": demoUser + "/src/data-tools"},
			&Transcript{title: "Clean up CSV import", context: 22900, output: 5400}, ""),
	}
}

var (
	demoZones = []MemZone{{"vm.objects", 120 << 20}, {"VM.map.entries", 70 << 20}, {"vnodes", 50 << 20}, {"namecache", 20 << 20},
		{"ubc_info", 18 << 20}, {"data.kalloc.16", 30 << 20}, {"data.kalloc.32", 24 << 20}, {"data.kalloc.128", 35 << 20},
		{"kalloc.type3.256", 20 << 20}, {"data.kalloc.1024", 4200 << 20}}
	demoSites = []MemSite{{0x403, 0, 16 << 30, "VM_KERN_COUNT_MANAGED"}, {0x403, 2, 5420 << 20, "VM_KERN_COUNT_WIRED"},
		{0x403, 9, 610 << 20, "VM_KERN_COUNT_WIRED_BOOT"}, {0x503, 10, 300 << 20, "VM_KERN_COUNT_BOOT_STOLEN"},
		{0x503, 11, 120 << 20, "VM_KERN_MEMORY_PTE"}, {0x503, 13, 60 << 20, "VM_KERN_MEMORY_IOKIT"},
		{0x503, 14, 50 << 20, "VM_KERN_COUNT_RESERVED"}, {0x101, 41, 180 << 20, ""}, {0x101, 44, 90 << 20, ""},
		{0x101, 52, 20 << 20, ""}, {0x102, 0xfffffe0007c1a000, 10 << 20, ""}}
)

type demoWorld struct {
	rnd      *rand.Rand
	at       float64
	busy     uint64
	idle     uint64
	counters map[string]map[int]float64
}

func newDemoWorld() *demoWorld {
	return &demoWorld{rnd: rand.New(rand.NewPCG(7, 11)),
		counters: map[string]map[int]float64{"cpu": {}, "read": {}, "write": {}, "energy": {}, "gpu": {}}}
}

func (w *demoWorld) jitter(v float64) float64 { return v * (0.7 + 0.6*w.rnd.Float64()) }

func (w *demoWorld) scan(dt float64) *scanned {
	w.at += dt
	s := &scanned{at: w.at, procs: map[int]Proc{}, mem: map[int]float64{}, cmd: map[int]string{}, cwd: map[int]string{},
		counters: map[string]map[int]float64{}, z: zprintFrom(demoZones, resolveSites(slices.Clone(demoSites)))}
	load := 0.0
	add := func(c string, pid int, rate float64) { w.counters[c][pid] += rate * dt }
	for _, p := range demoProcs {
		s.procs[p.pid] = Proc{p.ppid, p.path}
		s.cmd[p.pid] = strings.TrimSpace(p.path + " " + p.args)
		s.cwd[p.pid] = p.cwd
		s.mem[p.pid] = p.mb * 1024 * (1 + 0.004*w.rnd.Float64())
		cpu := w.jitter(p.cpu)
		load += cpu
		add("cpu", p.pid, cpu/100)
		add("read", p.pid, w.jitter(p.kbs)*1024*0.4)
		add("write", p.pid, w.jitter(p.kbs)*1024*0.6)
		add("energy", p.pid, w.jitter(p.watt))
		add("gpu", p.pid, w.jitter(p.gpu)/100)
	}
	kernel := w.jitter(11)
	load += kernel
	add("cpu", 0, kernel/100)
	add("read", 0, w.jitter(300)*1024)
	add("write", 0, w.jitter(900)*1024)
	add("energy", 0, w.jitter(1.1))
	w.busy += uint64(load * dt * 100)
	w.idle += uint64((800 - load) * dt * 100)
	s.busy, s.idle, s.all = w.busy, w.idle, s.procs
	for c, m := range w.counters {
		s.counters[c] = map[int]float64{}
		for pid, v := range m {
			s.counters[c][pid] = v
		}
	}
	return s
}

type demoCell struct {
	r         rune
	fg        int
	bold, dim bool
	rev, bg   bool
}

type demoFrame struct {
	rows [][]demoCell
	secs float64
}

type recorder struct {
	screen [][]demoCell
	frames []demoFrame
	y, x   int
	pen    demoCell
}

func newRecorder() *recorder {
	r := &recorder{}
	r.clear()
	return r
}

func (r *recorder) clear() {
	r.screen = make([][]demoCell, demoRows)
	for y := range r.screen {
		r.screen[y] = slices.Repeat([]demoCell{{r: ' ', fg: -1}}, demoCols)
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	s := string(b)
	for len(s) > 0 {
		if !strings.HasPrefix(s, "\x1b[") {
			c, n := utf8.DecodeRuneInString(s)
			if r.x < demoCols {
				p := r.pen
				p.r = c
				r.screen[r.y][r.x] = p
			}
			r.x++
			s = s[n:]
			continue
		}
		end := strings.IndexAny(s[2:], "mHJK") + 2
		params, final := s[2:end], s[end]
		s = s[end+1:]
		switch final {
		case 'J':
			r.clear()
		case 'K':
			for x := r.x; x < demoCols; x++ {
				r.screen[r.y][x] = demoCell{r: ' ', fg: -1}
			}
		case 'H':
			row, _, _ := strings.Cut(params, ";")
			r.y, r.x = atoi(row)-1, 0
		case 'm':
			r.pen = demoCell{fg: -1}
			fields := strings.Split(params, ";")
			for i := 0; i < len(fields); i++ {
				switch fields[i] {
				case "1":
					r.pen.bold = true
				case "2":
					r.pen.dim = true
				case "7":
					r.pen.rev = true
				case "38":
					r.pen.fg = atoi(fields[i+2])
					i += 2
				case "48":
					r.pen.bg = true
					i += 2
				}
			}
		}
	}
	rows := make([][]demoCell, demoRows)
	for y := range rows {
		rows[y] = slices.Clone(r.screen[y])
	}
	r.frames = append(r.frames, demoFrame{rows: rows, secs: 0.25})
	return len(b), nil
}

type demo struct {
	t     *testing.T
	app   *App
	world *demoWorld
	rec   *recorder
}

func (d *demo) publish() {
	col := d.app.col
	sc := d.world.scan(0.5)
	col.sampler.roles = rolesFrom(sc, demoClaude())
	mode, _, _, _ := col.state()
	if r := col.sampler.sample(sc, modeNamed(mode)); r != nil {
		col.update(func() { col.roots[mode], col.version = r, col.version+1 })
	}
	if mode == "mem" || col.roots["mem"] == nil {
		m := map[string]*Node{}
		for _, v := range []string{"program", "tree"} {
			m[v] = buildMemTree(sc.z, sc.mem, sc.procs, col.sampler.roles, 409600, v)
		}
		col.update(func() { col.roots["mem"], col.version = m, col.version+1 })
	}
}

func (d *demo) show(secs float64) {
	d.publish()
	d.app.refreshData()
	d.app.draw()
	d.app.t.refresh()
	d.rec.frames[len(d.rec.frames)-1].secs = secs
	if nav := d.app.nav; nav != nil {
		marked := slices.IndexFunc(d.rec.screen, func(row []demoCell) bool { return row[0].r == '▶' })
		want := -1
		if r := nav.focusRow(); r >= nav.top && r < nav.top+nav.height {
			want = demoListTop + r - nav.top
		}
		if rev := d.rec.screen[demoListTop-2][0].rev; marked != want || rev != (nav.focusRow() >= 0) {
			d.t.Fatalf("frame %d: marker on screen row %d, want %d, panel reversed %v", len(d.rec.frames)-1, marked, want, rev)
		}
	}
}

func (d *demo) moveTo(secs float64, want func(*Node) bool) {
	for {
		i, cur := slices.IndexFunc(d.app.nav.list(), want), d.app.nav.cursor
		switch {
		case i < 0:
			d.t.Fatalf("frame %d: no row to move to", len(d.rec.frames)-1)
		case i == cur:
			return
		case i < cur:
			d.keys(secs, keyUp)
		default:
			d.keys(secs, keyDown)
		}
	}
}

func (d *demo) zoomInto(secs float64, p int) {
	d.moveTo(secs, pid(p))
	nav := d.app.nav
	if !nav.expanded(nav.focusedTrail()) {
		d.keys(secs, keyRight)
	}
	d.keys(secs, keyRight)
	if nav.current().Pid != p {
		d.t.Fatalf("frame %d: zoom did not reach pid %d", len(d.rec.frames)-1, p)
	}
}

func named(name string) func(*Node) bool { return func(n *Node) bool { return n.Name == name } }
func pid(p int) func(*Node) bool         { return func(n *Node) bool { return n.Pid == p } }

func (d *demo) keys(secs float64, ks ...int) {
	for _, k := range ks {
		d.app.handleKey(k)
		d.show(secs)
	}
}

func (d *demo) typed(secs float64, text string) {
	for _, c := range text + "\r" {
		d.app.t.keys <- keyOf(c)
	}
	d.keys(secs, '/')
}

func keyOf(c rune) int {
	if c == '\r' {
		return keyEnter
	}
	return int(c)
}

func (d *demo) live(n int, secs float64) {
	for range n {
		d.show(secs)
	}
}

func TestDemo(t *testing.T) {
	home, reduced = demoUser, false
	windowSize = func() (int, int) { return demoRows, demoCols }
	kmods = map[uint64]string{41: "com.apple.AGXG14G", 44: "com.apple.iokit.IOSurface", 52: "com.apple.driver.AppleDCP"}
	symbols = map[uint64]string{0xfffffe0007c1a000: "audio_dma_buffers"}
	modeNamed("cpu").capacity = 800
	rec := newRecorder()
	term := &terminal{keys: make(chan int, 64), out: bufio.NewWriterSize(rec, 1<<20), hasColors: true, colors256: true}
	col := &Collector{mode: "mem", wake: make(chan struct{}, 1), updated: make(chan struct{}, 1), sampler: &Sampler{}, roots: map[string]map[string]*Node{}}
	d := &demo{t: t, app: &App{t: term, col: col, seenVersion: -1, view: "program", colors: Colors{}}, world: newDemoWorld(), rec: rec}
	d.world.scan(0.5)
	col.sampler.push(d.world.scan(0.5))

	d.show(2.5)
	d.keys(1.2, keyDown)
	d.keys(3.0, keyRight)
	d.keys(1.2, keyDown)
	d.keys(1.2, keyRight)
	d.keys(1.2, keyDown, keyRight)
	d.keys(4.0, keyDown)
	d.keys(1.2, '-', keyUp)
	d.keys(2.0, keyRight)
	d.keys(1.2, '-')
	d.keys(1.2, 'c')
	d.moveTo(1.1, named("claude"))
	d.keys(3.6, keyRight)
	d.keys(1.2, keyDown, keyDown)
	d.keys(1.2, keyHome, 't')
	d.zoomInto(1.1, 1810)
	d.keys(1.1, '-')
	d.zoomInto(1.1, 1821)
	d.zoomInto(1.1, 1822)
	d.keys(3.5, '-')
	d.keys(3.0, keyRight)
	d.keys(4.0, '+')
	d.moveTo(1.1, pid(2125))
	d.live(1, 1.2)
	d.keys(3.5, 'm')
	d.keys(1.2, 't', 'd', 'e', 'g', 'm')
	d.typed(1.8, "claude")
	d.keys(1.2, keyEsc, keyHome)

	svg := demoSVG(rec.frames)
	path := filepath.Join("docs", "demo.svg")
	if err := os.MkdirAll("docs", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(svg), 0o644); err != nil {
		t.Fatal(err)
	}
	total := 0.0
	for _, f := range rec.frames {
		total += f.secs
	}
	t.Logf("%s: %d frames, %.1fs, %d bytes", path, len(rec.frames), total, len(svg))
}

const (
	cellW, cellH   = 8.4, 18.0
	fontSize       = 14
	pad, barH      = 16.0, 34.0
	defaultFg, bgc = "#d0d0d0", "#16181d"
)

func xterm(c int) string {
	if c < 0 {
		return defaultFg
	}
	if c >= 232 {
		v := 8 + 10*(c-232)
		return fmt.Sprintf("#%02x%02x%02x", v, v, v)
	}
	if c < 16 {
		return []string{"#000000", "#cd3131", "#0dbc79", "#e5e510", "#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5",
			"#666666", "#f14c4c", "#23d18b", "#f5f543", "#3b8eea", "#d670d6", "#29b8db", "#ffffff"}[c]
	}
	steps := []int{0, 95, 135, 175, 215, 255}
	c -= 16
	return fmt.Sprintf("#%02x%02x%02x", steps[c/36], steps[c/6%6], steps[c%6])
}

func xmlText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

var shade = map[rune]string{'█': "1", '▓': ".75", '▒': ".5", '░': ".25"}

func demoRow(cells []demoCell) string {
	var b strings.Builder
	for x := 0; x < len(cells); {
		c := cells[x]
		end := x + 1
		for end < len(cells) && cells[end].fg == c.fg && cells[end].bold == c.bold && cells[end].dim == c.dim && cells[end].rev == c.rev && cells[end].bg == c.bg &&
			(shade[cells[end].r] != "") == (shade[c.r] != "") && (shade[c.r] == "" || cells[end].r == c.r) {
			end++
		}
		text := string(mapf(cells[x:end], func(c demoCell) rune { return c.r }))
		fg, x0, w := xterm(c.fg), num(float64(x)*cellW), num(float64(end-x)*cellW)
		opacity := ""
		if c.dim {
			opacity = ` opacity=".55"`
		}
		if c.bg {
			fmt.Fprintf(&b, `<rect x="%s" width="%s" height="%s" fill="%s"/>`, x0, w, num(cellH), xterm(236))
		}
		switch {
		case shade[c.r] != "":
			fmt.Fprintf(&b, `<rect x="%s" y="1" width="%s" height="%s" fill="%s" fill-opacity="%s"%s/>`, x0, w, num(cellH-2), fg, shade[c.r], opacity)
		case c.rev:
			fmt.Fprintf(&b, `<rect x="%s" width="%s" height="%s" fill="%s"%s/>`, x0, w, num(cellH), fg, opacity)
			if strings.TrimSpace(text) != "" {
				fmt.Fprintf(&b, `<text x="%s" y="13" textLength="%s" fill="%s"%s>%s</text>`, x0, w, bgc, boldAttr(c.bold), xmlText(text))
			}
		case strings.TrimSpace(text) != "":
			trimmed := strings.TrimRight(text, " ")
			tw := num(float64(len([]rune(trimmed))) * cellW)
			fmt.Fprintf(&b, `<text x="%s" y="13" textLength="%s" fill="%s"%s%s>%s</text>`, x0, tw, fg, boldAttr(c.bold), opacity, xmlText(trimmed))
		}
		x = end
	}
	return b.String()
}

func boldAttr(bold bool) string {
	if bold {
		return ` font-weight="bold"`
	}
	return ""
}

func demoSVG(frames []demoFrame) string {
	screenW, screenH := demoCols*cellW, demoRows*cellH
	stride := screenW + 10*cellW
	width, height := screenW+2*pad, screenH+barH+pad
	rowIDs, defs := map[string]int{}, &strings.Builder{}
	var strip, keys strings.Builder
	total := 0.0
	for _, f := range frames {
		total += f.secs
	}
	at := 0.0
	for i, f := range frames {
		fmt.Fprintf(&strip, `<g transform="translate(%s)">`, num(float64(i)*stride))
		for y, cells := range f.rows {
			row := demoRow(cells)
			if row == "" {
				continue
			}
			id, ok := rowIDs[row]
			if !ok {
				id = len(rowIDs)
				rowIDs[row] = id
				fmt.Fprintf(defs, `<g id="r%d">%s</g>`, id, row)
			}
			fmt.Fprintf(&strip, `<use href="#r%d" y="%s"/>`, id, num(float64(y)*cellH))
		}
		strip.WriteString("</g>")
		fmt.Fprintf(&keys, "%s%%{transform:translateX(%spx)}", strconv.FormatFloat(at/total*100, 'f', 3, 64), num(-float64(i)*stride))
		at += f.secs
	}
	fmt.Fprintf(&keys, "100%%{transform:translateX(%spx)}", num(-float64(len(frames)-1)*stride))
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s" font-family="ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,'DejaVu Sans Mono',monospace" font-size="%d">`,
		num(width), num(height), num(width), num(height), fontSize)
	fmt.Fprintf(&b, `<style>text{white-space:pre}.strip{animation:play %.2fs steps(1,end) infinite}@keyframes play{%s}</style>`, total, keys.String())
	fmt.Fprintf(&b, `<defs>%s</defs>`, defs.String())
	fmt.Fprintf(&b, `<rect width="%s" height="%s" rx="10" fill="%s"/>`, num(width), num(height), bgc)
	fmt.Fprintf(&b, `<rect width="%s" height="%s" rx="10" fill="#2a2d35"/><rect y="%s" width="%s" height="10" fill="#2a2d35"/>`, num(width), num(barH-6), num(barH-16), num(width))
	for i, c := range []string{"#ff5f57", "#febc2e", "#28c840"} {
		fmt.Fprintf(&b, `<circle cx="%d" cy="%s" r="6" fill="%s"/>`, 20+i*20, num((barH-6)/2), c)
	}
	fmt.Fprintf(&b, `<text x="%s" y="%s" text-anchor="middle" fill="#9a9ea8" font-size="13">hog</text>`, num(width/2), num((barH-6)/2+4.5))
	fmt.Fprintf(&b, `<svg x="%s" y="%s" width="%s" height="%s"><g class="strip">%s</g></svg>`, num(pad), num(barH), num(screenW), num(screenH), strip.String())
	b.WriteString("</svg>\n")
	return b.String()
}
