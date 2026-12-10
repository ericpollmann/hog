# hog

What is using this Mac's memory, CPU, disk, energy and GPU, grouped by program or by process tree, with the kernel broken down by subsystem.

```
Memory by program, 22.8 GB RAM
 10.8 GB  Google Chrome
    8.2 GB  Google Chrome Helper (Renderer) x61
    1.7 GB  Google Chrome Helper x9
  4.3 GB  macOS
    1.1 GB  zones  all kernel pools
    0.9 GB  VM_KERN_COUNT_BOOT_STOLEN  set aside at boot for firmware and GPU
```

macOS only. Interactive when stdout is a terminal; `--print` writes a plain report.

## Install

```
go install github.com/ericpollmann/hog@latest
```

Or download `hog` from the releases page. A downloaded binary is quarantined by Gatekeeper until you clear it:

```
xattr -d com.apple.quarantine hog
```

### Full view: install setuid root

Without root, macOS only lets hog read your own processes. Other users' processes, kernel_task and the kernel zone breakdown show up as one "Needs root" row. For the full view:

```
sudo install -o root -g wheel -m 4755 "$(go env GOPATH)/bin/hog" /usr/local/bin/hog
```

When started setuid, hog launches a copy of itself as `hog --collect`, which keeps root, clears its environment and only reads process and kernel statistics. The main process then drops root permanently and verifies it cannot regain it, so the screen, the kill key and everything else run as you.

## Usage

```
hog [N] [NAME] [--print] [--cpu | --disk | --energy | --gpu] [--tree] [--selftest]
```

- `N`: rows per group in `--print` output.
- `NAME`: show only that program, for example `hog "Google Chrome"`.
- `--tree`: group by process tree instead of by program.

## Keys

| Key | Action |
|---|---|
| ↑ ↓ PgUp PgDn Home | move |
| → / ← | expand or zoom in / collapse or zoom out |
| `-` `+` | collapse all / expand all |
| `m` `c` `d` `e` `g` | memory, CPU, disk, energy, GPU |
| `t` | program view / process tree view |
| `/` | filter |
| `i` | details |
| `k` `K` | kill (SIGTERM / SIGKILL), after confirmation |
| Space | pause |
| `q` | quit |

## Where the numbers come from

- Memory: `phys_footprint` from `proc_pid_rusage`, the figure Activity Monitor and `top` show.
- CPU, disk and energy: rates of the cumulative counters in `proc_pid_rusage`, sampled 5 times a second over a 1 second window.
- GPU: `accumulatedGPUTime` per process from the GPU driver's IORegistry entries.
- Kernel memory: `mach_memory_info`, the same source as `zprint`.

`hog --selftest` runs the built-in checks.
