package main

import (
	"bufio"
	"cmp"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

const (
	keyDown, keyUp, keyLeft, keyRight, keyHome, keyBackspace = 258, 259, 260, 261, 262, 263
	keyNPage, keyPPage, keyEnter, keyResize, keyEsc          = 338, 339, 343, 410, 27
	noKey                                                    = -1
	hint                                                     = "↑↓ select  →/← open/close, in/out  -/+ all  k/K kill  i info  / filter  t tree  m mem  c cpu  d disk  e energy  g gpu  space pause  q quit"
)

type attr uint32

const (
	aBold attr = 1 << iota
	aDim
	aReverse
	aShade
)

type cell struct {
	r rune
	a attr
}

var (
	escKeys = map[string]int{
		"[A": keyUp, "[B": keyDown, "[C": keyRight, "[D": keyLeft, "OA": keyUp, "OB": keyDown, "OC": keyRight, "OD": keyLeft,
		"[H": keyHome, "OH": keyHome, "[1~": keyHome, "[7~": keyHome, "[5~": keyPPage, "[6~": keyNPage, "OM": keyEnter,
	}
	plainKeys = map[byte]int{10: keyEnter, 13: keyEnter, 127: keyBackspace, 8: keyBackspace}
	colors8   = map[int]int{33: 4, 214: 3, 39: 6, 208: 3, 41: 2, 199: 5, 226: 3, 141: 5, 51: 6, 203: 1, 118: 2}
	active    atomic.Pointer[terminal]
)

type terminal struct {
	mu                   sync.Mutex
	saved                *unix.Termios
	h, w                 int
	cur, prev            [][]cell
	keys                 chan int
	hasColors, colors256 bool
	out                  *bufio.Writer
}

func openTerminal() *terminal {
	term := os.Getenv("TERM")
	t := &terminal{keys: make(chan int, 64), out: bufio.NewWriterSize(os.Stdout, 1<<16),
		hasColors: term != "" && term != "dumb",
		colors256: strings.Contains(term, "256") || slices.Contains([]string{"truecolor", "24bit"}, os.Getenv("COLORTERM"))}
	if saved, err := unix.IoctlGetTermios(0, unix.TIOCGETA); err == nil {
		t.saved = saved
		raw := *saved
		raw.Lflag &^= unix.ICANON | unix.ECHO
		raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
		unix.IoctlSetTermios(0, unix.TIOCSETA, &raw)
	}
	active.Store(t)
	t.out.WriteString("\x1b[?1049h\x1b[?25l\x1b[2J")
	t.out.Flush()
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	go func() {
		for range winch {
			t.keys <- keyResize
		}
	}()
	go t.readInput()
	return t
}

func restoreTerminal() {
	t := active.Swap(nil)
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.out.WriteString("\x1b[0m\x1b[?25h\x1b[?1049l")
	t.out.Flush()
	if t.saved != nil {
		unix.IoctlSetTermios(0, unix.TIOCSETA, t.saved)
	}
}

func (t *terminal) readInput() {
	in := make(chan byte, 256)
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := os.Stdin.Read(buf)
			for _, b := range buf[:n] {
				in <- b
			}
			if err != nil {
				close(in)
				return
			}
		}
	}()
	delay := 25 * time.Millisecond
	if ms, err := strconv.Atoi(os.Getenv("ESCDELAY")); err == nil {
		delay = time.Duration(ms) * time.Millisecond
	}
	next := func() (byte, bool) {
		select {
		case b, ok := <-in:
			return b, ok
		case <-time.After(delay):
			return 0, false
		}
	}
	for b := range in {
		if b != keyEsc {
			t.keys <- cmp.Or(plainKeys[b], int(b))
			continue
		}
		c, ok := next()
		if !ok || (c != '[' && c != 'O') {
			t.keys <- keyEsc
			if ok {
				t.keys <- cmp.Or(plainKeys[c], int(c))
			}
			continue
		}
		seq := []byte{c}
		for d, ok := next(); ok; d, ok = next() {
			seq = append(seq, d)
			if d >= 0x40 && d <= 0x7e {
				break
			}
		}
		if k, ok := escKeys[string(seq)]; ok {
			t.keys <- k
		}
	}
}

func (t *terminal) readKey(wake <-chan struct{}) int {
	t.refresh()
	select {
	case k := <-t.keys:
		return k
	case <-wake:
	case <-time.After(time.Second):
	}
	return noKey
}

var windowSize = func() (h, w int) {
	if ws, err := unix.IoctlGetWinsize(1, unix.TIOCGWINSZ); err == nil && ws.Row > 0 && ws.Col > 0 {
		return int(ws.Row), int(ws.Col)
	}
	return 24, 80
}

func (t *terminal) erase() {
	h, w := windowSize()
	if h != t.h || w != t.w {
		t.h, t.w, t.prev = h, w, nil
	}
	t.cur = make([][]cell, h)
	for y := range t.cur {
		t.cur[y] = slices.Repeat([]cell{{' ', 0}}, w)
	}
}

func (t *terminal) put(y, x int, text string, a attr) {
	if y < 0 || x < 0 || y >= t.h {
		return
	}
	end := t.w
	if y == t.h-1 {
		end--
	}
	for _, r := range text {
		if x >= end {
			break
		}
		t.cur[y][x] = cell{r, a}
		x++
	}
}

func (t *terminal) sgr(a attr) string {
	s := "\x1b[0"
	shade := ";4"
	if t.colors256 {
		shade = ";48;5;236"
	}
	for i, code := range []string{";1", ";2", ";7", shade} {
		if a&(1<<i) != 0 {
			s += code
		}
	}
	if c := int(a>>8) - 1; c >= 0 && t.colors256 {
		s += ";38;5;" + strconv.Itoa(c)
	} else if c >= 0 {
		s += ";3" + strconv.Itoa(c)
	}
	return s + "m"
}

func (t *terminal) refresh() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cur == nil {
		return
	}
	if t.prev == nil {
		t.out.WriteString("\x1b[0m\x1b[2J")
	}
	for y, row := range t.cur {
		if t.prev != nil && slices.Equal(row, t.prev[y]) {
			continue
		}
		fmt.Fprintf(t.out, "\x1b[%d;1H", y+1)
		last := len(row) - 1
		for last >= 0 && row[last] == (cell{' ', 0}) {
			last--
		}
		var a attr
		for _, c := range row[:last+1] {
			if c.a != a {
				t.out.WriteString(t.sgr(c.a))
				a = c.a
			}
			t.out.WriteRune(c.r)
		}
		t.out.WriteString("\x1b[0m\x1b[K")
	}
	t.out.Flush()
	t.prev = slices.Clone(t.cur)
}

func (t *terminal) pair(color int) attr {
	if !t.hasColors {
		return 0
	}
	if !t.colors256 {
		color = cmp.Or(colors8[color], 7)
	}
	return attr(color+1) << 8
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

func cut(s string, n int) string {
	r := []rune(s)
	return string(r[:max(0, min(n, len(r)))])
}
