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

static host_t host(void) {
	static host_t h;
	if (!h) h = mach_host_self();
	return h;
}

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
	if (host_processor_info(host(), PROCESSOR_CPU_LOAD_INFO, &cnt, &info, &icnt)) return -1;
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
	if (host_statistics64(host(), HOST_VM_INFO64, (host_info64_t)&vm, &n)) return 0;
	return ((uint64_t)vm.internal_page_count - vm.purgeable_count + vm.wire_count + vm.total_uncompressed_pages_in_compressor) * vm_kernel_page_size;
}

static kern_return_t priv_port(host_priv_t *p) { return host_get_host_priv_port(host(), p); }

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
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

var (
	tickSecs    = float64(C.tick_seconds())
	kmods       = map[uint64]string{}
	symbols     = map[uint64]string{}
	symbolsMu   sync.Mutex
	lazySymbols bool
)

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
	host := C.host()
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

func gpuTimes() map[int]float64 {
	var pids [1024]C.int
	var ns [1024]C.uint64_t
	out := map[int]float64{}
	for i := range max(int(C.gpu_times(&pids[0], &ns[0], C.int(len(pids)))), 0) {
		out[int(pids[i])] += float64(ns[i]) / 1e9
	}
	return out
}

func procCwd(pid int) string {
	var cwd [C.MAXPATHLEN]C.char
	C.pid_cwd(C.int(pid), &cwd[0])
	return C.GoString(&cwd[0])
}

func freeKB() float64 {
	free, _ := unix.SysctlUint32("vm.page_free_count")
	spec, _ := unix.SysctlUint32("vm.page_speculative_count")
	return float64(free+spec) * float64(os.Getpagesize()) / 1024
}
