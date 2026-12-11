package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Outcome is what the agent writes in .review/outcomes/<id>.json.
type Outcome struct {
	Status  string  `json:"status"`
	Reply   *string `json:"reply"`
	Live    *bool   `json:"live"`    // done: false when the site needs a deploy to show it
	Preview string  `json:"preview"` // done, not live: .review/previews/<id>.png
}

// live is the outcome's live, true when the agent leaves it out.
func (o Outcome) live() bool { return o.Live == nil || *o.Live }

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
		var preview string
		if valid {
			if o.Status == "done" && !o.live() && o.Preview != "" {
				preview = h.previewData(folder, o.Preview)
			}
			if preview == "" {
				o.Preview = ""
			}
			h.snapshotOutcome(folder, id, o.Status)
			h.apply(folder, id, o)
		} else {
			h.log.Printf("ignored outcome %s: no status", f)
		}
		consume(f, before)
		if valid {
			push := map[string]any{
				"type": "outcome", "folder": folder, "id": id,
				"status": o.Status, "reply": o.Reply,
			}
			if o.Status == "done" {
				push["live"] = o.live()
			}
			if preview != "" {
				push["preview"] = preview
			}
			h.push(push)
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
			if o.Status == "done" {
				r["live"] = o.live()
				delete(r, "preview")
				if o.Preview != "" {
					r["preview"] = o.Preview
				}
			}
			if o.Status != "working" {
				delete(r, "publishing") // published, or a question about it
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

// previewData is the agent's preview image as a data URL, if it is a png, jpg
// or webp file of at most maxPreview bytes in .review/previews of the folder;
// "" (and a line in the log) otherwise.
func (h *host) previewData(folder, preview string) string {
	refuse := func(why string) string {
		h.log.Printf("preview %q in %s skipped: %s", preview, folder, why)
		return ""
	}
	p := filepath.FromSlash(preview)
	if !filepath.IsAbs(p) {
		p = filepath.Join(folder, p)
	}
	dir, err := filepath.EvalSymlinks(previewsDir(folder))
	if err != nil {
		return refuse("no previews folder")
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return refuse("not found")
	}
	if rel, err := filepath.Rel(dir, real); err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsRune(rel, filepath.Separator) {
		return refuse("not in .review/previews")
	}
	if info, err := os.Lstat(filepath.Clean(p)); err != nil || !info.Mode().IsRegular() {
		return refuse("not a plain file")
	}
	types := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}
	mime := types[strings.ToLower(filepath.Ext(real))]
	if mime == "" {
		return refuse("not a png, jpg or webp image")
	}
	info, err := os.Stat(real)
	if err != nil || info.Size() > maxPreview {
		return refuse("bigger than 700 KB")
	}
	data, err := os.ReadFile(real)
	if err != nil {
		return refuse(err.Error())
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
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
