package main

import (
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	chromeHint     = "Tab names per process: Chrome menu Window > Task Manager (right-click a column header to add Process ID)"
	claudeHint     = "● busy  ○ idle  ◆ waiting for you   ctx: context size now   out: output tokens so far"
	memInterval    = 2 * time.Second
	sampleInterval = 200 * time.Millisecond
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--collect" {
		collectorMain()
		return
	}
	setupCollector()
	n, app, mode, forcePrint, view := 10, "", "mem", false, "program"
	for _, a := range os.Args[1:] {
		switch {
		case a == "--selftest":
			selftest()
			return
		case strings.HasPrefix(a, "--") && modeNamed(a[2:]) != nil:
			mode = a[2:]
		case a == "--tree":
			view = "tree"
		case a == "--print":
			forcePrint = true
		case isDigits(a):
			n = atoi(a)
		default:
			app = a
		}
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		sig := <-sigs
		restoreTerminal()
		if sig == syscall.SIGINT {
			os.Exit(0)
		}
		os.Exit(128 + int(sig.(syscall.Signal)))
	}()
	_, err := unix.IoctlGetTermios(1, unix.TIOCGETA)
	if tty := err == nil; forcePrint || app != "" || !tty {
		printMain(n, app, mode, view, tty && os.Getenv("NO_COLOR") == "")
	} else {
		interactive(mode, view)
	}
}
