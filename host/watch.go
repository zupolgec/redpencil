package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Outcome is what the agent writes in .review/outcomes/<id>.json.
type Outcome struct {
	Status string  `json:"status"`
	Reply  *string `json:"reply"`
}

// watch replaces the folders whose outcomes are watched.
func (h *host) watch(folders []string) {
	var clean []string
	for _, f := range folders {
		if abs, err := filepath.Abs(expandHome(f)); err == nil {
			clean = append(clean, abs)
		}
	}
	h.watchMu.Lock()
	h.watched = clean
	h.watchMu.Unlock()
	h.log.Printf("watching %d folders", len(clean))
}

func (h *host) watchLoop(stop <-chan struct{}) {
	tick := time.NewTicker(h.every)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			h.watchMu.Lock()
			folders := h.watched
			h.watchMu.Unlock()
			for _, f := range folders {
				h.collect(f)
			}
		}
	}
}

// collect applies the outcome files of a folder and tells the extension.
func (h *host) collect(folder string) {
	files, _ := filepath.Glob(filepath.Join(outcomesDir(folder), "*.json"))
	if len(files) == 0 {
		return
	}
	sortByTime(files)
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".json")
		o, before, ok := readOutcome(f)
		if !ok {
			continue // half written: read it again next time
		}
		valid := o.Status != "" && validID.MatchString(id)
		if valid {
			h.snapshotOutcome(folder, id, o.Status)
			h.apply(folder, id, o)
		} else {
			h.log.Printf("ignored outcome %s: no status", f)
		}
		consume(f, before)
		if valid {
			h.push(map[string]any{
				"type": "outcome", "folder": folder, "id": id,
				"status": o.Status, "reply": o.Reply,
			})
		}
	}
}

// readOutcome parses an outcome file. ok is false when it can't be read yet.
func readOutcome(f string) (o Outcome, before os.FileInfo, ok bool) {
	before, err := os.Stat(f)
	if err != nil {
		return o, nil, false
	}
	data, err := os.ReadFile(f)
	if err != nil || json.Unmarshal(data, &o) != nil {
		return o, nil, false
	}
	return o, before, true
}

// consume removes an outcome file that was read, unless the agent wrote it
// again meanwhile. Moving it aside first means a write that starts now
// creates a new file instead of landing in the one being removed.
func consume(f string, before os.FileInfo) {
	aside := f + ".read"
	if os.Rename(f, aside) != nil {
		return
	}
	after, err := os.Stat(aside)
	if err == nil && os.SameFile(before, after) && after.Size() == before.Size() &&
		after.ModTime().Equal(before.ModTime()) {
		os.Remove(aside)
		return
	}
	if _, err := os.Lstat(f); os.IsNotExist(err) {
		os.Rename(aside, f) // read it again next time
		return
	}
	os.Remove(aside) // a newer one is already there
}

func (h *host) apply(folder, id string, o Outcome) {
	h.storeMu.Lock()
	defer h.storeMu.Unlock()
	items, err := loadRecords(folder)
	if err != nil {
		h.log.Printf("outcome %s in %s: %v", id, folder, err)
		return
	}
	found := false
	for _, r := range items {
		if r["id"] == id {
			r["status"] = o.Status
			if o.Reply != nil {
				r["reply"] = *o.Reply
			}
			found = true
		}
	}
	if !found {
		return
	}
	if err := saveRecords(folder, items); err != nil {
		h.log.Printf("outcome %s in %s: %v", id, folder, err)
	}
}

func sortByTime(files []string) {
	times := map[string]time.Time{}
	for _, f := range files {
		if info, err := os.Stat(f); err == nil {
			times[f] = info.ModTime()
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return times[files[i]].Before(times[files[j]]) })
}
