package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const labelWidth = 70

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
	home = os.Getenv("HOME")
)

func visCommand(s string) string {
	return ctrlRe.ReplaceAllStringFunc(s, func(c string) string { return cmp.Or(visEscapes[c], "^"+string(c[0]+64)) })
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
