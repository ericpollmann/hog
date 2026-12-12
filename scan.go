package main

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const (
	needsRoot        = "Other - needs root"
	siteType         = 0xff
	siteKmod         = 1
	siteKernel       = 2
	siteCounter      = 3
	siteWired        = 0x100
	siteHide         = 0x200
	vmKernMemoryZone = 12
)

var (
	snapshot  func(string) (*Snapshot, error)
	reduced   bool
	collectMu sync.Mutex
	started   = time.Now()
	argCache  = map[int]cachedArgs{}
)

type cachedArgs struct {
	start unix.Timeval
	comm  string
	args  []string
}

type scanned struct {
	at, used   float64
	busy, idle uint64
	procs, all map[int]Proc
	mem        map[int]float64
	counters   map[string]map[int]float64
	cmd, cwd   map[int]string
	z          Zprint
}

func fatal(err error) {
	restoreTerminal()
	fmt.Fprintln(os.Stderr, "hog:", err)
	os.Exit(1)
}

func resolveSites(sites []MemSite) []MemSite {
	for i, s := range sites {
		switch {
		case s.Name != "":
		case s.Flags&siteType == siteKmod:
			sites[i].Name = kmodName(s.Site)
		case s.Flags&siteType == siteKernel:
			sites[i].Name = kernelSymbol(s.Site)
		default:
			sites[i].Name = fmt.Sprintf("site %d", s.Site)
		}
	}
	return sites
}

func zprintFrom(zones []MemZone, sites []MemSite) Zprint {
	z := Zprint{map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}}
	var total uint64
	for _, zn := range zones {
		kb := int(zn.Size / 1024)
		switch {
		case zn.Size == 0:
		case strings.Contains(zn.Name, "kalloc"):
			z.KS[zn.Name[strings.LastIndexByte(zn.Name, '.')+1:]] += kb
			z.ZN["kalloc"] += kb
		default:
			z.ZN[zn.Name] += kb
		}
		total += zn.Size
	}
	for _, s := range sites {
		kb := int(s.Size / 1024)
		switch {
		case s.Flags&siteHide != 0:
			if s.Site == vmKernMemoryZone && total == 0 {
				z.W["zones"] = kb
			}
		case s.Flags&siteType == siteCounter && s.Flags&siteWired == 0:
			z.T[s.Name] = kb
		case s.Size > 0:
			z.W[s.Name] += kb
		}
	}
	if total > 0 {
		z.W["zones"] = int(total / 1024)
	}
	return z
}

func collect(wantCwd bool) *scanned {
	collectMu.Lock()
	defer collectMu.Unlock()
	kinfo, _ := unix.SysctlKinfoProcSlice("kern.proc.all")
	var need []string
	live := map[int]bool{}
	for _, k := range kinfo {
		pid, comm := int(k.Proc.P_pid), unix.ByteSliceToString(k.Proc.P_comm[:])
		if c, ok := argCache[pid]; pid != 0 && (!ok || c.start != k.Proc.P_starttime || c.comm != comm) {
			argCache[pid] = cachedArgs{start: k.Proc.P_starttime, comm: comm}
			need = append(need, strconv.Itoa(pid))
		}
		live[pid] = true
	}
	maps.DeleteFunc(argCache, func(pid int, _ cachedArgs) bool { return !live[pid] })
	snap, err := snapshot(strings.Join(need, " "))
	if err != nil {
		fatal(err)
	}
	for pid, args := range snap.Args {
		if c, ok := argCache[pid]; ok {
			c.args = args
			argCache[pid] = c
		}
	}
	s := &scanned{at: time.Since(started).Seconds(), used: float64(snap.Used) / 1024, busy: snap.Busy, idle: snap.Idle,
		procs: map[int]Proc{}, mem: map[int]float64{}, cmd: map[int]string{}, cwd: map[int]string{},
		counters: map[string]map[int]float64{"cpu": {}, "read": {}, "write": {}, "energy": {}, "gpu": gpuTimes()},
		z:        zprintFrom(snap.Zones, resolveSites(snap.Sites))}
	for _, k := range kinfo {
		pid, c := int(k.Proc.P_pid), argCache[int(k.Proc.P_pid)]
		if pid == 0 {
			continue
		}
		s.procs[pid] = Proc{int(k.Eproc.Ppid), c.comm}
		if len(c.args) > 0 {
			s.procs[pid], s.cmd[pid] = Proc{int(k.Eproc.Ppid), cmp.Or(c.args[0], c.comm)}, visCommand(strings.Join(c.args, " "))
		}
		if wantCwd {
			s.cwd[pid] = procCwd(pid)
		}
	}
	for _, u := range snap.Usage {
		_, ok := s.procs[u.Pid]
		if ok {
			s.mem[u.Pid] = u.Mem
		}
		if c := s.counters; ok || u.Pid == 0 {
			c["cpu"][u.Pid], c["read"][u.Pid], c["write"][u.Pid], c["energy"][u.Pid] = u.CPU, u.Read, u.Write, u.Energy
		}
	}
	s.all = s.procs
	if reduced {
		s.all = maps.Clone(s.procs)
		keep := map[int]bool{}
		for pid := range s.mem {
			for p := pid; p > 0 && !keep[p]; p = s.procs[p].Ppid {
				keep[p] = true
			}
		}
		maps.DeleteFunc(s.procs, func(pid int, _ Proc) bool { return !keep[pid] })
	}
	return s
}

func withOthers(root *Node, used float64) *Node {
	if rest := used - sumSize(root.Children); rest > 0 {
		root.Children = append(root.Children, newNode(needsRoot, rest, "macOS and other users' processes", "others", noPid, nil))
		root.sort()
	}
	return root
}

func memTrees(s *scanned, roles map[int]string, views ...string) map[string]*Node {
	free, out := freeKB(), map[string]*Node{}
	for _, v := range views {
		out[v] = buildMemTree(s.z, s.mem, s.procs, roles, free, v)
		if reduced {
			withOthers(out[v], s.used)
		}
	}
	return out
}
