# hog

hog shows what is using your Mac's memory, CPU, disk, energy and GPU, one line per program, in the terminal. It also breaks macOS's own memory use into its parts, which Activity Monitor and `top` show only as one large number.

It is meant for the moment when the fan spins up, the battery drains quickly or the Mac feels slow, and you want to know which program is responsible and what it is doing.

![hog running in a terminal](docs/demo.svg)

hog runs on macOS only. It has been tested on Apple silicon; it builds for Intel Macs too, but has not been tried on one.

## Why it exists

My MacBook Pro kept getting hot and slow, and Activity Monitor did not make it clear why. hog is what I wrote to find out. Two things it showed me:

- **Chrome was nearly always the largest user of memory**, often by several gigabytes, and the main reason the Mac started swapping. I now restart Chrome more often and keep fewer tabs open.
- **macOS itself had quietly lost about 4 GB.** After a period of heavy swapping, one of the kernel's memory pools (the `kalloc` pool for 1024-byte blocks) had grown to about 4 GB and never shrank again. That memory was gone until I rebooted, which on a 24 GB machine is a large share. It looks like a macOS kernel bug. Activity Monitor only shows this as part of one large "wired memory" number. hog breaks it down to the individual pool.

The first version was a Python script that ran `top`, `ps` and other system tools and took several seconds to show its first screen. This version is written in Go, reads everything directly from macOS, has no dependencies on other tools, and shows its first screen almost immediately.

## What it shows

- **Five measurements.** Memory, CPU, disk reads and writes, energy use in watts, and GPU time. CPU, disk, energy and GPU are averages over the last second.
- **Grouped by program.** A program such as Chrome runs as dozens of separate processes (one per tab, extension and so on). hog adds them up under one "Google Chrome" line, which you can expand to see the parts. For Chrome, the parts are labelled by role: tab or frame, extension, GPU.
- **Or grouped by process tree.** Every process on macOS is started by another process, its parent. The process tree view shows that parent and child structure, so you can see, for example, everything a terminal window or a build command started.
- **macOS's own memory.** Memory the kernel uses for itself is broken down into its subsystems: memory pools for kernel data structures ("zones"), memory set aside at boot for firmware and the GPU, file system caches, and so on, each with a short plain description.
- **What each process is doing.** Where it can, hog labels a process with its working directory and a short form of its command line, so that five processes all named `node` can be told apart.
- **Claude Code sessions.** If you run Claude Code, each session is labelled with its title, whether it is busy, idle or waiting for you, how large its context is, how many output tokens it has produced, and its working directory. hog reads this from the session files under `~/.claude`.

## Install

With Homebrew, which builds hog from source:

```
brew tap ericpollmann/hog https://github.com/ericpollmann/hog
brew install ericpollmann/hog/hog
```

Or with Go installed (cgo is used, so the Xcode command line tools are also needed: `xcode-select --install`):

```
go install github.com/ericpollmann/hog@latest
```

This puts `hog` in `$(go env GOPATH)/bin`, usually `~/go/bin`.

hog works as installed, but shows only your own processes. See "Seeing everything" below for the full view.

## Using it

Run `hog`. If the output goes to a terminal, you get an interactive screen that updates five times a second. If you pipe the output somewhere, or pass `--print`, hog writes one plain report and exits.

```
hog [N] [NAME] [--print] [--cpu | --disk | --energy | --gpu] [--tree]
```

| Argument | Meaning |
|---|---|
| `--cpu`, `--disk`, `--energy`, `--gpu` | Start on that measurement instead of memory. |
| `--tree` | Group by process tree instead of by program. |
| `--print` | Write a plain report instead of the interactive screen. |
| `NAME` | Report on one program only, for example `hog "Google Chrome"`. |
| `N` | Number of rows to show per group in the report (default 10). |

Colour is turned off when the `NO_COLOR` environment variable is set.

### The screen

A bar across the top shows the total for the current measurement and how it splits between the largest programs. Below it is the list, largest first.

| Key | Action |
|---|---|
| ↑ ↓ PgUp PgDn Home | Move through the list |
| → or Enter | Expand a line, or zoom in to it |
| ← or Backspace | Collapse a line, or zoom back out |
| `-` `+` | Collapse all / expand all |
| `m` `c` `d` `e` `g` | Switch to memory, CPU, disk, energy, GPU |
| `t` | Switch between the program view and the process tree view |
| `/` | Filter the list by name, label or process number |
| `i` | Show details for the selected item |
| `k` / `K` | Ask the selected program to quit (SIGTERM) / force it to quit (SIGKILL). hog asks for confirmation first. |
| Space | Pause updates |
| `q` | Quit |

The list is re-sorted five times a second, so lines move. The selected item is shown on its own line above the list, with its live numbers, and that line never moves. Until you move, the selection stays on the top item of the list; pressing Home goes back to that. In the list itself the selected item is marked with ▶ and a faint background. ↑ and ↓ pick the item above or below it in the list as it is now. The list only scrolls when you move the selection off screen; updates never scroll it, and switching measurement or view starts at the top while keeping your selection. If the selected item exits, its line is marked "gone" until you select another. Keys such as `i` and `k` always act on the selected item.

The kill keys only work on processes that belong to you; macOS refuses the rest. hog also refuses to kill the kernel or its memory entries.

## Seeing everything: why hog needs root

macOS lets an ordinary program read the statistics of your own processes only. Without extra permission, hog shows your processes in full, and puts everything else (system services, other users' processes) into a single "Other - needs root" line. The CPU use of `kernel_task` and the breakdown of the kernel's memory pools are also missing.

To see everything, hog needs to run as root, the administrator account. The convenient way is to install it "setuid root": a permission bit on the file that makes macOS run the program as root no matter who starts it.

If you installed with Homebrew:

```
sudo install -o root -g wheel -m 4755 "$(brew --prefix)/bin/hog" /usr/local/bin/hog
```

If you installed with Go:

```
sudo install -o root -g wheel -m 4755 "$(go env GOPATH)/bin/hog" /usr/local/bin/hog
```

Repeat this after each upgrade, since it is a copy. Make sure `/usr/local/bin` comes before Homebrew's or Go's `bin` folder in your `PATH`, or run `/usr/local/bin/hog`. You can also run `sudo hog` occasionally instead of installing it this way.

## Is that safe?

A setuid root program is a trust decision: a bug in it can give an ordinary user root. hog is written to keep the part that holds root as small as possible.

- When hog starts as root, it first starts a second copy of itself, `hog --collect`, and keeps a pipe to it. This collector keeps root. It clears its environment, accepts nothing on its input except a list of process numbers, and only ever reads statistics and sends them back. It does not open files you name, write anything or run other programs.
- The main program then gives up root permanently and checks that it cannot get it back. If that check fails, hog exits. Everything you interact with (the screen, the keys, the kill command, reading your Claude Code session files) runs as you, with your normal permissions.
- The collector is started with root temporarily set aside, so it only gets root because the installed file itself is setuid root, not because it inherits it.

What a local user can learn from a setuid hog that they could not learn before: the sizes of the kernel's memory pools, which macOS normally shows only to root. Per-process memory, CPU use and command lines are already visible to every user through `ps` and `top`.

If you would rather not install a setuid binary, use `sudo hog` when you need the full view, or use hog without root.

## Technical details

### Where each number comes from

| Measurement | Source |
|---|---|
| Process memory | `ri_phys_footprint` from `proc_pid_rusage`. This is the same number as the Memory column in Activity Monitor and MEM in `top`. |
| CPU | `ri_user_time + ri_system_time` from `proc_pid_rusage` (`rusage_info_v6`). |
| Disk | `ri_diskio_bytesread` and `ri_diskio_byteswritten` from the same call. These count reads and writes that reach the storage device. |
| Energy | `ri_energy_nj`, the kernel's per-process energy estimate in nanojoules, from the same call. |
| GPU | `accumulatedGPUTime` from the GPU driver's per-client entries in the IORegistry. Each entry's `IOUserClientCreator` names the owning process, and its `AppUsage` array holds the time counters. |
| Kernel memory | `mach_memory_info` through the host privilege port. This is the same data that `zprint` shows, and it is why the kernel breakdown needs root. |
| Free and total memory | `host_statistics64` and the `vm.page_free_count` / `vm.page_speculative_count` sysctls. |
| Process list and parents | `proc_listallpids` and `sysctl` `kern.proc.all`. |
| Command lines | `sysctl` `kern.procargs2`. hog reads the arguments only, never the environment variables stored next to them. |
| Working directories | `proc_pidinfo` with `PROC_PIDVNODEPATHINFO`. |

CPU, disk, energy and GPU are cumulative counters: they only go up. hog samples them every 200 milliseconds and reports the change over roughly the last second, divided by the time elapsed. That gives a rate (percent of a core, bytes per second, watts) that reacts quickly without jumping on every sample.

### Grouping

In the program view, a process belongs to the app bundle it was started from (the `Something.app` in its executable path), or to its executable name when it is not part of an app. Chrome and other Chromium-based programs start helper processes with flags such as `--type=renderer` or `--extension-process`; hog uses those flags to label each helper's role. In the process tree view, processes are arranged under their parent process.

Claude Code sessions are found through the session files in `~/.claude*/sessions/`, which record each session's process number, status and working directory. The title and token counts come from the end of that session's transcript file.

### The collector

The collector and the main program talk over a pipe using Go's `gob` encoding. The main program sends a line of process numbers whose command lines it wants; the collector replies with one snapshot of all process counters, the kernel memory data and those command lines. When hog runs without root, the same collection code runs inside the main program instead, with the reduced view.

### Why it is fast

A full report takes about a tenth of a second. Tools such as `top` take closer to a second to produce the same numbers, because they measure rates by waiting between two samples. hog reads the kernel's counters directly through the calls listed above, reads slower sources such as Claude Code session files at the same time as the counters rather than after them, and keeps a running window of samples, so the interactive screen always has a current one-second average to show.

### Source files

hog is 3,075 lines of Go in one `main` package, the usual layout for a single command. Its only dependency outside the standard library is `golang.org/x/sys`.

| Lines | File | What it does |
|---:|---|---|
| 517 | [`app.go`](app.go) | interactive screen and keys |
| 408 | [`tree.go`](tree.go) | grouping by program and by process tree |
| 385 | [`nav.go`](nav.go) | cursor, focus, opening and closing rows |
| 340 | [`snapshot.go`](snapshot.go) | reading counters from macOS, through C |
| 297 | [`roles.go`](roles.go) | Chrome roles and Claude sessions |
| 267 | [`terminal.go`](terminal.go) | terminal drawing and input |
| 204 | [`print.go`](print.go) | the plain `--print` report |
| 188 | [`scan.go`](scan.go) | one full sample of the machine |
| 136 | [`rates.go`](rates.go) | per-second rates over the last second |
| 135 | [`collector.go`](collector.go) | the small part that keeps root |
| 88 | [`bar.go`](bar.go) | coloured bar at the top |
| 57 | [`main.go`](main.go) | arguments |
| 53 | [`util.go`](util.go) | small helpers |

The tests ([`nav_test.go`](nav_test.go), [`tree_test.go`](tree_test.go), [`rates_test.go`](rates_test.go) and the shared [`fixture_test.go`](fixture_test.go)) add 476 lines. [`demo_test.go`](demo_test.go), 535 lines, draws the animation and runs only with `-tags demo`.

### The demo animation

The animation at the top of this file is drawn by hog's own screen code from made-up processes, not recorded from a real Mac. Regenerate `docs/demo.svg` with `go test -tags demo -run TestDemo .`.

## License

See [LICENSE](LICENSE).
