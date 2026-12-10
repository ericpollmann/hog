package main

import (
	"bufio"
	"cmp"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"sync"
	"syscall"
)

func collectorMain() {
	os.Clearenv()
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	if os.Geteuid() == 0 {
		syscall.Setuid(0)
	}
	enc := gob.NewEncoder(os.Stdout)
	take, err := newCollector(true)
	hello := &Snapshot{}
	if err != nil {
		hello.Err = err.Error()
	}
	if enc.Encode(hello) != nil || err != nil {
		return
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		if enc.Encode(take(in.Text())) != nil {
			return
		}
	}
}

func startCollector() (func(string) (*Snapshot, error), error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, "--collect")
	cmd.Env = []string{}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if uid := os.Getuid(); uid != 0 {
		if err := syscall.Seteuid(uid); err != nil {
			return nil, err
		}
		defer syscall.Seteuid(0)
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	dec := gob.NewDecoder(out)
	var hello Snapshot
	if err := dec.Decode(&hello); err != nil || hello.Err != "" {
		in.Close()
		cmd.Wait()
		return nil, cmp.Or(err, errors.New(hello.Err))
	}
	var mu sync.Mutex
	return func(req string) (*Snapshot, error) {
		mu.Lock()
		defer mu.Unlock()
		var s Snapshot
		if _, err := io.WriteString(in, req+"\n"); err != nil {
			return nil, err
		}
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("collector: %w", err)
		}
		return &s, nil
	}, nil
}

func dropRoot(uid, gid int, sudo bool) error {
	if os.Geteuid() != 0 || uid == 0 {
		return nil
	}
	if sudo {
		if err := syscall.Setgroups([]int{gid}); err != nil {
			return err
		}
	}
	if err := syscall.Setgid(gid); err != nil {
		return err
	}
	if err := syscall.Setuid(uid); err != nil {
		return err
	}
	if os.Getuid() != uid || os.Geteuid() != uid || os.Getgid() != gid || os.Getegid() != gid || syscall.Seteuid(0) == nil {
		return errors.New("could not drop root privileges")
	}
	if u, err := user.LookupId(strconv.Itoa(uid)); sudo && err == nil {
		home = u.HomeDir
	}
	return nil
}

func setupCollector() {
	uid, gid, sudo := os.Getuid(), os.Getgid(), os.Getuid() == 0 && os.Getenv("SUDO_UID") != ""
	if sudo {
		uid, gid = atoi(os.Getenv("SUDO_UID")), atoi(os.Getenv("SUDO_GID"))
	}
	if os.Geteuid() == 0 {
		snapshot, _ = startCollector()
	}
	if err := dropRoot(uid, gid, sudo); err != nil {
		fmt.Fprintln(os.Stderr, "hog:", err)
		os.Exit(1)
	}
	if snapshot == nil {
		take, _ := newCollector(false)
		snapshot, reduced = func(req string) (*Snapshot, error) { return take(req), nil }, true
	}
}

var rootHint = sync.OnceValue(func() string {
	exe, _ := os.Executable()
	return "Reduced view without root. Full breakdown: sudo install -o root -g wheel -m 4755 " + exe + " /usr/local/bin/hog"
})
