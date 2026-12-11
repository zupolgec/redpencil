package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// served is one review server started by `redpencil open`: the extension
// asks the host which folder (and which agent thread) is behind an origin.
type served struct {
	Origin  string  `json:"origin"`
	Folder  string  `json:"folder"`
	Thread  *string `json:"thread"`
	Page    string  `json:"page"`
	Prompt  string  `json:"prompt,omitempty"` // extra instructions for the agent, from --prompt
	Started string  `json:"started"`
	PID     int     `json:"pid"`
}

// registryPath is served.json in the user config folder:
// ~/Library/Application Support/redpencil on macOS, ~/.config/redpencil
// (or under XDG_CONFIG_HOME) on Linux.
func registryPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "redpencil", "served.json")
}

// withRegistry runs change on the registry under a file lock (several
// servers and commands write it) and saves it if change returns true.
func withRegistry(change func(items []served) ([]served, bool)) error {
	p := registryPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(p+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	items, err := readRegistry()
	if err != nil {
		return err
	}
	items, save := change(items)
	if !save {
		return nil
	}
	if items == nil {
		items = []served{}
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(p, append(data, '\n'))
}

// readRegistry reads served.json; a missing or broken file is an empty list.
func readRegistry() ([]served, error) {
	data, err := os.ReadFile(registryPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []served
	if json.Unmarshal(data, &items) != nil {
		return nil, nil
	}
	return items, nil
}

// register adds or replaces the entry for e.Origin.
func register(e served) error {
	return withRegistry(func(items []served) ([]served, bool) {
		out := []served{e}
		for _, it := range items {
			if it.Origin != e.Origin {
				out = append(out, it)
			}
		}
		return out, true
	})
}

// unregister removes the entry for origin, if it is still this process's.
func unregister(origin string, pid int) error {
	return withRegistry(func(items []served) ([]served, bool) {
		out := []served{}
		for _, it := range items {
			if it.Origin != origin || (pid != 0 && it.PID != pid) {
				out = append(out, it)
			}
		}
		return out, len(out) != len(items)
	})
}

// lookupServed is the registry entry for origin (localhost counts as 127.0.0.1).
func lookupServed(origin string) (served, bool) {
	o := normalizeOrigin(origin)
	items, _ := readRegistry()
	for _, it := range items {
		if it.Origin == o {
			return it, true
		}
	}
	return served{}, false
}

// normalizeOrigin is scheme://host:port with localhost written 127.0.0.1.
func normalizeOrigin(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return origin
	}
	host := u.Hostname()
	if host == "localhost" {
		host = "127.0.0.1"
	}
	if p := u.Port(); p != "" {
		host += ":" + p
	}
	return u.Scheme + "://" + host
}

// status is what a review server says about itself at /__redpencil.
type status struct {
	Redpencil string `json:"redpencil"`
	Folder    string `json:"folder"`
	Page      string `json:"page"`
	PID       int    `json:"pid"`
}

// probe asks the server at origin who it is; ok is false when nothing (or
// something else) answers.
func probe(origin string) (status, bool) {
	client := http.Client{Timeout: 700 * time.Millisecond}
	resp, err := client.Get(origin + "/__redpencil")
	if err != nil {
		return status{}, false
	}
	defer resp.Body.Close()
	var s status
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&s) != nil || s.Redpencil == "" {
		return status{}, false
	}
	return s, true
}

// liveServed is the registry without servers that stopped without saying
// so (killed, crashed); those entries are dropped from the file.
func liveServed() []served {
	items, _ := readRegistry()
	alive := make([]bool, len(items))
	var wg sync.WaitGroup
	for i, it := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, ok := probe(it.Origin)
			alive[i] = ok && s.Folder == it.Folder
		}()
	}
	wg.Wait()
	live := []served{}
	dead := map[string]int{}
	for i, it := range items {
		if alive[i] {
			live = append(live, it)
		} else {
			dead[it.Origin] = it.PID
		}
	}
	if len(dead) > 0 {
		withRegistry(func(items []served) ([]served, bool) {
			out := []served{}
			for _, it := range items {
				if pid, ok := dead[it.Origin]; !ok || pid != it.PID {
					out = append(out, it)
				}
			}
			return out, len(out) != len(items)
		})
	}
	return live
}

// servedOrigins lists the origins of the review servers running now.
func servedOrigins() []string {
	out := []string{}
	for _, it := range liveServed() {
		out = append(out, it.Origin)
	}
	return out
}

// siteInfo answers the `site` request.
func siteInfo(origin string) map[string]any {
	e, ok := lookupServed(origin)
	if !ok {
		return map[string]any{"folder": nil, "thread": nil, "page": nil}
	}
	return map[string]any{"folder": e.Folder, "thread": e.Thread, "page": e.Page}
}

// suggestFor is suggest, with the folder of a review server first.
func suggestFor(origin string) []string {
	found := suggest(origin)
	e, ok := lookupServed(origin)
	if !ok {
		return found
	}
	out := []string{e.Folder}
	for _, f := range found {
		if f != e.Folder && len(out) < maxSuggestions {
			out = append(out, f)
		}
	}
	return out
}

// ownerInstructions is the --prompt file of the review served at origin,
// for comments sent to that review's folder; "" when there is none.
func ownerInstructions(folder, origin string) string {
	e, ok := lookupServed(origin)
	if !ok || e.Prompt == "" || !sameFolder(e.Folder, folder) {
		return ""
	}
	data, err := os.ReadFile(e.Prompt)
	if err != nil || len(data) == 0 {
		return ""
	}
	return ownerBlock(e.Prompt, string(data))
}

func sameFolder(a, b string) bool {
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}
