package main

/*
#include <dlfcn.h>
#include <libproc.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <mach/mach.h>
#include <mach/mach_error.h>
#include <mach/mach_time.h>
#include <mach_debug/mach_debug.h>
#include <IOKit/IOKitLib.h>
#include <IOKit/kext/KextManager.h>
#include <stdio.h>

static int pid_usage(int pid, uint64_t *out) {
	struct rusage_info_v6 ri;
	if (proc_pid_rusage(pid, RUSAGE_INFO_V6, (rusage_info_t *)&ri) != 0) return -1;
	out[0] = ri.ri_phys_footprint;
	out[1] = ri.ri_user_time + ri.ri_system_time;
	out[2] = ri.ri_diskio_bytesread;
	out[3] = ri.ri_diskio_byteswritten;
	out[4] = ri.ri_energy_nj;
	return 0;
}

static void pid_cwd(int pid, char *cwd) {
	struct proc_vnodepathinfo vi;
	if (proc_pidinfo(pid, PROC_PIDVNODEPATHINFO, 0, &vi, sizeof vi) > 0) strlcpy(cwd, vi.pvi_cdir.vip_path, MAXPATHLEN);
}

static int cpu_ticks(uint64_t *busy, uint64_t *idle) {
	natural_t cnt;
	processor_info_array_t info;
	mach_msg_type_number_t icnt;
	if (host_processor_info(mach_host_self(), PROCESSOR_CPU_LOAD_INFO, &cnt, &info, &icnt)) return -1;
	processor_cpu_load_info_t load = (processor_cpu_load_info_t)info;
	*busy = *idle = 0;
	for (natural_t i = 0; i < cnt; i++) {
		*busy += (uint64_t)load[i].cpu_ticks[CPU_STATE_USER] + load[i].cpu_ticks[CPU_STATE_SYSTEM] + load[i].cpu_ticks[CPU_STATE_NICE];
		*idle += load[i].cpu_ticks[CPU_STATE_IDLE];
	}
	vm_deallocate(mach_task_self(), (vm_address_t)info, icnt * sizeof(integer_t));
	return 0;
}

static double tick_seconds(void) {
	mach_timebase_info_data_t tb;
	mach_timebase_info(&tb);
	return (double)tb.numer / tb.denom / 1e9;
}

static uint64_t used_bytes(void) {
	vm_statistics64_data_t vm;
	mach_msg_type_number_t n = HOST_VM_INFO64_COUNT;
	if (host_statistics64(mach_host_self(), HOST_VM_INFO64, (host_info64_t)&vm, &n)) return 0;
	return ((uint64_t)vm.internal_page_count - vm.purgeable_count + vm.wire_count + vm.total_uncompressed_pages_in_compressor) * vm_kernel_page_size;
}

static kern_return_t priv_port(host_priv_t *p) { return host_get_host_priv_port(mach_host_self(), p); }

static void dealloc(void *p, size_t n) { vm_deallocate(mach_task_self(), (vm_address_t)p, n); }

typedef struct { void *data, *obj; } CSRef;

static int kernel_symbol(uint64_t addr, char *out, int n) {
	if (!dlopen("/System/Library/PrivateFrameworks/CoreSymbolication.framework/CoreSymbolication", RTLD_LAZY)) return -1;
	CSRef (*create)(void) = dlsym(RTLD_DEFAULT, "CSSymbolicatorCreateWithMachKernel");
	CSRef (*symbol)(CSRef, uint64_t, uint64_t) = dlsym(RTLD_DEFAULT, "CSSymbolicatorGetSymbolWithAddressAtTime");
	const char *(*name)(CSRef) = dlsym(RTLD_DEFAULT, "CSSymbolGetName");
	void (*release)(CSRef) = dlsym(RTLD_DEFAULT, "CSRelease");
	if (!create || !symbol || !name || !release) return -1;
	CSRef s = create();
	if (!s.obj) return -1;
	const char *found = name(symbol(s, addr, 0x80000000u));
	if (found) strlcpy(out, found, n);
	release(s);
	return found ? 0 : -1;
}

#define FN(f) typeof(&f) p_##f = dlsym(RTLD_DEFAULT, #f); if (!p_##f) return -1;

static int kext_names(char *out, int n) {
	if (!dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", RTLD_LAZY)) return -1;
	FN(KextManagerCopyLoadedKextInfo) FN(CFStringCreateWithCString) FN(CFArrayCreate) FN(CFDictionaryGetCount)
	FN(CFDictionaryGetKeysAndValues) FN(CFDictionaryGetValue) FN(CFNumberGetValue) FN(CFStringGetCString) FN(CFRelease)
	const CFArrayCallBacks *callbacks = dlsym(RTLD_DEFAULT, "kCFTypeArrayCallBacks");
	if (!callbacks) return -1;
	const void *keys[] = {p_CFStringCreateWithCString(NULL, "CFBundleIdentifier", kCFStringEncodingUTF8),
		p_CFStringCreateWithCString(NULL, "OSBundleLoadTag", kCFStringEncodingUTF8)};
	CFArrayRef wanted = p_CFArrayCreate(NULL, keys, 2, callbacks);
	CFDictionaryRef loaded = p_KextManagerCopyLoadedKextInfo(NULL, wanted);
	int len = 0;
	if (loaded) {
		CFIndex count = p_CFDictionaryGetCount(loaded);
		const void **kexts = malloc(count * sizeof *kexts);
		p_CFDictionaryGetKeysAndValues(loaded, NULL, kexts);
		for (CFIndex i = 0; i < count && len < n; i++) {
			CFStringRef id = p_CFDictionaryGetValue(kexts[i], keys[0]);
			CFNumberRef tag = p_CFDictionaryGetValue(kexts[i], keys[1]);
			char buf[256];
			int t;
			if (id && tag && p_CFNumberGetValue(tag, kCFNumberIntType, &t) && p_CFStringGetCString(id, buf, sizeof buf, kCFStringEncodingUTF8))
				len += snprintf(out + len, n - len, "%d %s\n", t, buf);
		}
		free(kexts);
		p_CFRelease(loaded);
	}
	p_CFRelease(wanted);
	p_CFRelease(keys[0]);
	p_CFRelease(keys[1]);
	return loaded ? (len < n ? len : n) : -1;
}

static int gpu_times(int *pids, uint64_t *ns, int n) {
	if (!dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", RTLD_LAZY)) return -1;
	FN(IOServiceMatching) FN(IOServiceGetMatchingServices) FN(IOIteratorNext) FN(IORegistryEntryGetChildIterator)
	FN(IORegistryEntryCreateCFProperty) FN(IOObjectRelease) FN(CFStringCreateWithCString) FN(CFStringGetCString)
	FN(CFGetTypeID) FN(CFArrayGetTypeID) FN(CFArrayGetCount) FN(CFArrayGetValueAtIndex) FN(CFDictionaryGetValue)
	FN(CFNumberGetValue) FN(CFRelease)
	CFStringRef creator = p_CFStringCreateWithCString(NULL, "IOUserClientCreator", kCFStringEncodingUTF8);
	CFStringRef usage = p_CFStringCreateWithCString(NULL, "AppUsage", kCFStringEncodingUTF8);
	CFStringRef gpu = p_CFStringCreateWithCString(NULL, "accumulatedGPUTime", kCFStringEncodingUTF8);
	io_iterator_t accs, kids;
	io_object_t acc, kid;
	int len = 0;
	if (p_IOServiceGetMatchingServices(MACH_PORT_NULL, p_IOServiceMatching("IOAccelerator"), &accs) == KERN_SUCCESS) {
		while ((acc = p_IOIteratorNext(accs))) {
			if (p_IORegistryEntryGetChildIterator(acc, kIOServicePlane, &kids) == KERN_SUCCESS) {
				while ((kid = p_IOIteratorNext(kids))) {
					CFStringRef who = p_IORegistryEntryCreateCFProperty(kid, creator, NULL, 0);
					CFArrayRef apps = p_IORegistryEntryCreateCFProperty(kid, usage, NULL, 0);
					char buf[256];
					if (len < n && who && apps && p_CFGetTypeID(apps) == p_CFArrayGetTypeID() &&
						p_CFStringGetCString(who, buf, sizeof buf, kCFStringEncodingUTF8) && sscanf(buf, "pid %d", &pids[len]) == 1) {
						ns[len] = 0;
						for (CFIndex i = 0; i < p_CFArrayGetCount(apps); i++) {
							CFNumberRef t = p_CFDictionaryGetValue(p_CFArrayGetValueAtIndex(apps, i), gpu);
							int64_t v = 0;
							if (t && p_CFNumberGetValue(t, kCFNumberSInt64Type, &v)) ns[len] += v;
						}
						len++;
					}
					if (who) p_CFRelease(who);
					if (apps) p_CFRelease(apps);
					p_IOObjectRelease(kid);
				}
				p_IOObjectRelease(kids);
			}
			p_IOObjectRelease(acc);
		}
		p_IOObjectRelease(accs);
	}
	p_CFRelease(creator);
	p_CFRelease(usage);
	p_CFRelease(gpu);
	return len;
}
*/
import "C"

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

var (
	subTypeRe      = regexp.MustCompile(`--utility-sub-type=([A-Za-z_.]+)`)
	typeRe         = regexp.MustCompile(`--type=([a-z-]*)`)
	ctrlRe         = regexp.MustCompile("[\x00-\x1f\x7f]")
	visEscapes     = map[string]string{"\t": `\011`, "\n": `\012`, "\x7f": "^?"}
	interpreter    = regexp.MustCompile(`(?i)^(node|bun|deno|python[\d.]*|ruby|perl|php|java|bash|sh|zsh|osascript)$`)
	genericScripts = map[string]bool{"index.js": true, "main.js": true, "cli.js": true, "cli.mjs": true,
		"main.py": true, "__main__.py": true, "server.js": true}
	subTypeRoles = map[string]string{"network": "network", "storage": "storage", "audio": "audio",
		"video": "video decoding", "data_decoder": "data decoding", "data": "data decoding"}
	home     = os.Getenv("HOME")
	tickSecs = float64(C.tick_seconds())
)

const (
	labelWidth       = 70
	cpuWindow        = 1.1
	needsRoot        = "Needs root"
	siteType         = 0xff
	siteKmod         = 1
	siteKernel       = 2
	siteCounter      = 3
	siteWired        = 0x100
	siteHide         = 0x200
	vmKernMemoryZone = 12
)

func run(timeout time.Duration, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, _ := exec.CommandContext(ctx, name, args...).Output()
	if ctx.Err() != nil {
		return ""
	}
	return string(out)
}

func async[T any](f func() T) func() T {
	ch := make(chan T, 1)
	go func() { ch <- f() }()
	return sync.OnceValue(func() T { return <-ch })
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func isDigits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

func joinInts(ns []int, sep string) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, sep)
}

type Usage struct {
	Pid                           int
	Mem, CPU, Read, Write, Energy float64
}

type MemZone struct {
	Name string
	Size uint64
}

type MemSite struct {
	Flags, Site, Size uint64
	Name              string
}

type Snapshot struct {
	Err              string
	Usage            []Usage
	Args             map[int][]string
	Busy, Idle, Used uint64
	Zones            []MemZone
	Sites            []MemSite
}

func newCollector(priv bool) (func(string) *Snapshot, error) {
	host := C.mach_host_self()
	if priv {
		if os.Geteuid() != 0 {
			return nil, errors.New("not running as root")
		}
		var p C.host_priv_t
		if kr := C.priv_port(&p); kr != C.KERN_SUCCESS {
			return nil, errors.New("host_get_host_priv_port: " + C.GoString(C.mach_error_string(C.mach_error_t(kr))))
		}
		host = C.host_t(p)
	}
	return func(req string) *Snapshot { return takeSnapshot(host, req) }, nil
}

func procArgs(pid int) []string {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(b) < 4 {
		return nil
	}
	argc := int(binary.LittleEndian.Uint32(b))
	b = bytes.TrimLeft(b[4+max(bytes.IndexByte(b[4:], 0), 0):], "\x00")
	var args []string
	for len(args) < argc && len(b) > 0 {
		arg, rest, _ := bytes.Cut(b, []byte{0})
		args, b = append(args, string(arg)), rest
	}
	return args
}

func takeSnapshot(host C.host_t, req string) *Snapshot {
	s := &Snapshot{Args: map[int][]string{}, Used: uint64(C.used_bytes())}
	pids := make([]C.int, C.proc_listallpids(nil, 0)+64)
	n := C.proc_listallpids(unsafe.Pointer(&pids[0]), C.int(len(pids)*4))
	for _, pid := range pids[:max(n, 0)] {
		var u [5]C.uint64_t
		if C.pid_usage(pid, &u[0]) == 0 {
			s.Usage = append(s.Usage, Usage{int(pid), float64(u[0]) / 1024, float64(u[1]) * tickSecs, float64(u[2]), float64(u[3]), float64(u[4]) / 1e9})
		}
	}
	for _, f := range strings.Fields(req) {
		s.Args[atoi(f)] = procArgs(atoi(f))
	}
	var busy, idle C.uint64_t
	C.cpu_ticks(&busy, &idle)
	s.Busy, s.Idle = uint64(busy), uint64(idle)
	var names C.mach_zone_name_array_t
	var info C.mach_zone_info_array_t
	var sites C.mach_memory_info_array_t
	var nn, ni, ns C.mach_msg_type_number_t
	if C.mach_memory_info(C.host_priv_t(host), &names, &nn, &info, &ni, &sites, &ns) != C.KERN_SUCCESS {
		return s
	}
	zn, zi := unsafe.Slice(names, nn), unsafe.Slice(info, ni)
	for i := range min(len(zn), len(zi)) {
		s.Zones = append(s.Zones, MemZone{strings.ReplaceAll(C.GoString(&zn[i].mzn_name[0]), " ", "."), uint64(zi[i].mzi_cur_size)})
	}
	for _, m := range unsafe.Slice(sites, ns) {
		s.Sites = append(s.Sites, MemSite{uint64(m.flags), uint64(m.site), uint64(m.size), C.GoString(&m.name[0])})
	}
	C.dealloc(unsafe.Pointer(names), C.size_t(nn)*C.sizeof_mach_zone_name_t)
	C.dealloc(unsafe.Pointer(info), C.size_t(ni)*C.sizeof_mach_zone_info_t)
	C.dealloc(unsafe.Pointer(sites), C.size_t(ns)*C.sizeof_mach_memory_info_t)
	return s
}

var (
	snapshot    func(string) (*Snapshot, error)
	reduced     bool
	collectMu   sync.Mutex
	argCache    = map[int]cachedArgs{}
	kmods       = map[uint64]string{}
	symbols     = map[uint64]string{}
	symbolsMu   sync.Mutex
	lazySymbols bool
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

func visCommand(s string) string {
	return ctrlRe.ReplaceAllStringFunc(s, func(c string) string { return cmp.Or(visEscapes[c], "^"+string(c[0]+64)) })
}

func kmodName(id uint64) string {
	if _, ok := kmods[id]; !ok {
		kmods = map[uint64]string{}
		buf := make([]C.char, 1<<17)
		n := C.kext_names(&buf[0], C.int(len(buf)))
		for _, line := range strings.Split(C.GoStringN(&buf[0], max(n, 0)), "\n") {
			if tag, name, ok := strings.Cut(line, " "); ok {
				kmods[uint64(atoi(tag))] = name
			}
		}
		kmods[id] = cmp.Or(kmods[id], fmt.Sprintf("kmod %d", id))
	}
	return kmods[id]
}

func kernelSymbol(addr uint64) string {
	symbolsMu.Lock()
	_, known := symbols[addr]
	if !known {
		symbols[addr] = fmt.Sprintf("kernel 0x%x", addr)
	}
	symbolsMu.Unlock()
	resolve := func() {
		var buf [256]C.char
		if C.kernel_symbol(C.uint64_t(addr), &buf[0], C.int(len(buf))) == 0 {
			symbolsMu.Lock()
			symbols[addr] = C.GoString(&buf[0])
			symbolsMu.Unlock()
		}
	}
	if !known && lazySymbols {
		go resolve()
	} else if !known {
		resolve()
	}
	symbolsMu.Lock()
	defer symbolsMu.Unlock()
	return symbols[addr]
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
	s := &scanned{at: float64(time.Now().UnixNano()) / 1e9, used: float64(snap.Used) / 1024, busy: snap.Busy, idle: snap.Idle,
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
			var cwd [C.MAXPATHLEN]C.char
			C.pid_cwd(C.int(pid), &cwd[0])
			s.cwd[pid] = C.GoString(&cwd[0])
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

func chromiumRole(cmd string) string {
	for _, r := range [][2]string{{"--extension-process", "extension"}, {"--type=renderer", "tab or frame"}, {"--type=gpu-process", "GPU"}} {
		if strings.Contains(cmd, r[0]) {
			return r[1]
		}
	}
	if m := subTypeRe.FindStringSubmatch(cmd); m != nil {
		t, _, _ := strings.Cut(m[1], ".")
		return cmp.Or(subTypeRoles[t], t)
	}
	if m := typeRe.FindStringSubmatch(cmd); m != nil {
		return m[1]
	}
	return ""
}

func homeShort(path string) string {
	if path == home || strings.HasPrefix(path, home+"/") {
		return "~" + path[len(home):]
	}
	return path
}

func cwdLabel(path string) (string, bool) {
	return homeShort(path), path != "" && path != "/"
}

func scriptName(arg string) string {
	if strings.Contains(arg, "/node_modules/.bin/") {
		return base(arg)
	}
	b := base(strings.TrimRight(arg, "/"))
	if genericScripts[b] {
		dir := arg[:strings.LastIndexByte(arg, '/')+1]
		if strings.Trim(dir, "/") != "" {
			dir = strings.TrimRight(dir, "/")
		}
		return base(dir) + "/" + b
	}
	return b
}

func commandLabel(path, cmd string) string {
	rest, found := strings.CutPrefix(cmd, path)
	if !found {
		_, rest, _ = strings.Cut(cmd, " ")
	}
	args := strings.Fields(rest)
	if interpreter.MatchString(strings.TrimLeft(base(path), "-")) {
		for len(args) > 0 && strings.HasPrefix(args[0], "-") && args[0] != "-c" && args[0] != "-m" {
			args = args[1:]
		}
		if len(args) > 0 && (args[0] == "-c" || args[0] == "-m") {
			args = args[1:]
		}
		if len(args) > 0 {
			args[0] = scriptName(args[0])
		}
	}
	for i, a := range args {
		args[i] = homeShort(a)
	}
	if text := []rune(strings.Join(args, " ")); len(text) > labelWidth {
		return string(text[:labelWidth-3]) + "..."
	}
	return strings.Join(args, " ")
}

type Transcript struct {
	mu              sync.Mutex
	offset          int64
	title           string
	context, output int
	seen            map[string]bool
}

type usageLine struct {
	CustomTitle string `json:"customTitle"`
	AiTitle     string `json:"aiTitle"`
	Message     struct {
		ID    *string `json:"id"`
		Usage struct {
			Input       int `json:"input_tokens"`
			Output      int `json:"output_tokens"`
			CacheRead   int `json:"cache_read_input_tokens"`
			CacheCreate int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

func (t *Transcript) feed(text string) error {
	if t.seen == nil {
		t.seen = map[string]bool{}
	}
	for _, line := range strings.Split(text, "\n") {
		title := strings.Contains(line, `"aiTitle"`) || strings.Contains(line, `"customTitle"`)
		if !title && !(strings.Contains(line, `"usage"`) && strings.Contains(line, `"assistant"`)) {
			continue
		}
		var d usageLine
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			return err
		}
		if title {
			t.title = cmp.Or(d.CustomTitle, d.AiTitle, t.title)
			continue
		}
		id := "\x00"
		if d.Message.ID != nil {
			id = *d.Message.ID
		}
		if u := d.Message.Usage; !t.seen[id] {
			t.seen[id], t.output, t.context = true, t.output+u.Output, u.Input+u.CacheRead+u.CacheCreate
		}
	}
	return nil
}

var (
	transcriptsMu   sync.Mutex
	transcripts     = map[string]*Transcript{}
	accounts        sync.Map
	transcriptPaths sync.Map
)

func readTranscript(configDir, sessionID string) *Transcript {
	pattern := filepath.Join(configDir, "projects", "*", sessionID+".jsonl")
	paths, _ := transcriptPaths.Load(pattern)
	if paths == nil {
		if found, _ := filepath.Glob(pattern); len(found) > 0 {
			paths, _ = transcriptPaths.LoadOrStore(pattern, found)
		}
	}
	if paths == nil {
		return &Transcript{}
	}
	transcriptsMu.Lock()
	path := paths.([]string)[0]
	t := transcripts[path]
	if t == nil {
		t = &Transcript{}
		transcripts[path] = t
	}
	transcriptsMu.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		f.Seek(t.offset, 0)
		data, _ := io.ReadAll(f)
		end := bytes.LastIndexByte(data, '\n') + 1
		t.offset += int64(end)
		t.feed(strings.ToValidUTF8(string(data[:end]), "�"))
	}
	return &Transcript{title: t.title, context: t.context, output: t.output}
}

func account(configDir string) string {
	if v, ok := accounts.Load(configDir); ok {
		return v.(string)
	}
	name := filepath.Join(configDir, ".claude.json")
	if filepath.Base(configDir) == ".claude" {
		name = filepath.Join(home, ".claude.json")
	}
	var d struct {
		OAuth *struct {
			Email string `json:"emailAddress"`
		} `json:"oauthAccount"`
	}
	email := ""
	if b, err := os.ReadFile(name); err == nil && json.Unmarshal(b, &d) == nil && d.OAuth != nil {
		email = d.OAuth.Email
	}
	who, _, _ := strings.Cut(email, "@")
	accounts.Store(configDir, who)
	return who
}

func tokens(n int) string {
	if n >= 1000000 {
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	}
	return strconv.Itoa(int(math.RoundToEven(float64(n)/1000))) + "k"
}

func claudeLabel(info map[string]any, t *Transcript, who string) string {
	status, _ := info["status"].(string)
	name, _ := info["name"].(string)
	icon := map[string]string{"busy": "●", "idle": "○"}[status]
	if w := info["waitingFor"]; icon == "" && w != nil && w != false && w != "" && w != 0.0 {
		icon = "◆"
	}
	parts := []string{cmp.Or(icon, " ") + " " + name, t.title, who}
	if t.output != 0 {
		parts = append(parts, "ctx "+tokens(t.context), "out "+tokens(t.output))
	}
	cwd, _ := info["cwd"].(string)
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "  ") + whereSep + homeShort(cwd)
}

func claudeRoles() map[int]string {
	type session struct {
		info map[string]any
		dir  string
		pid  int
	}
	files, _ := filepath.Glob(filepath.Join(home, ".claude*", "sessions", "*.json"))
	var sessions []session
	who := map[string]bool{}
	for _, path := range files {
		var info map[string]any
		b, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(b, &info) != nil {
			continue
		}
		if pid, ok := info["pid"].(float64); ok && pid == math.Trunc(pid) {
			sessions = append(sessions, session{info, filepath.Dir(filepath.Dir(path)), int(pid)})
			who[account(lastOf(sessions).dir)] = true
		}
	}
	labels := make([]string, len(sessions))
	var wg sync.WaitGroup
	for i, s := range sessions {
		wg.Go(func() {
			id, _ := s.info["sessionId"].(string)
			w := ""
			if len(who) > 1 {
				w = account(s.dir)
			}
			labels[i] = claudeLabel(s.info, readTranscript(s.dir, id), w)
		})
	}
	wg.Wait()
	roles := map[int]string{}
	for i, s := range sessions {
		roles[s.pid] = labels[i]
	}
	return roles
}

func rolesFrom(s *scanned, claude map[int]string) map[int]string {
	roles := map[int]string{}
	for pid, p := range s.procs {
		cmd, ok := s.cmd[pid]
		if !ok {
			continue
		}
		if strings.Contains(cmd, " --type=") {
			roles[pid] = chromiumRole(cmd)
		} else {
			roles[pid] = commandLabel(p.Path, cmd)
		}
		if cwd, ok := cwdLabel(s.cwd[pid]); ok {
			roles[pid] += whereSep + cwd
		}
	}
	maps.Copy(roles, claude)
	return roles
}

func processRoles() map[int]string {
	claude := async(claudeRoles)
	return rolesFrom(collect(true), claude())
}

func freeKB() float64 {
	free, _ := unix.SysctlUint32("vm.page_free_count")
	spec, _ := unix.SysctlUint32("vm.page_speculative_count")
	return float64(free+spec) * float64(os.Getpagesize()) / 1024
}

func withOthers(root *Node, used float64) *Node {
	if rest := used - sumSize(root.Children); rest > 0 {
		root.Children = append(root.Children, newNode(needsRoot, rest, "other users' processes", "others", noPid, nil))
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

func gpuTimes() map[int]float64 {
	var pids [1024]C.int
	var ns [1024]C.uint64_t
	out := map[int]float64{}
	for i := range max(int(C.gpu_times(&pids[0], &ns[0], C.int(len(pids)))), 0) {
		out[int(pids[i])] += float64(ns[i]) / 1e9
	}
	return out
}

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
	if m.ticks && cur.busy+cur.idle > 0 && prev.busy+prev.idle > 0 {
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
