package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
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

// outcomeStatuses are the statuses an agent writes in an outcome file.
var outcomeStatuses = map[string]bool{"working": true, "done": true, "answered": true, "undone": true}

// pending is a comment the extension still has as sent or working (or waiting
// for an undo): watch answers with what the folder says of it now.
type pending struct {
	Folder string `json:"folder"`
	ID     string `json:"id"`
	Status string `json:"status"`
}

// watch replaces the folders whose outcomes are watched, and returns them.
func (h *host) watch(folders []string) []string {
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
	return clean
}

// reconcile pushes the status in comments.json of the pending comments whose
// status there differs from the extension's: an outcome whose push was lost
// (the extension was away, the message failed) reaches it this way.
func (h *host) reconcile(watched []string, list []pending) {
	in := map[string]bool{}
	for _, f := range watched {
		in[f] = true
	}
	want := map[string]map[string]string{} // folder → id → the extension's status
	for _, p := range list {
		folder, err := filepath.Abs(expandHome(p.Folder))
		if err != nil || !in[folder] || !validID.MatchString(p.ID) {
			continue
		}
		if want[folder] == nil {
			want[folder] = map[string]string{}
		}
		want[folder][p.ID] = p.Status
	}
	h.outcomeMu.Lock()
	defer h.outcomeMu.Unlock()
	for folder, ids := range want {
		h.storeMu.Lock()
		items, err := loadRecords(folder)
		h.storeMu.Unlock()
		if err != nil {
			h.log.Printf("comments of %s: %v", folder, err)
			continue
		}
		for _, r := range items {
			id, _ := r["id"].(string)
			theirs, asked := ids[id]
			status, _ := r["status"].(string)
			if asked && outcomeStatuses[status] && status != theirs {
				h.log.Printf("%s in %s: %s again (the extension has %s)", id, folder, status, theirs)
				h.pushOutcome(h.outcomeMessage(folder, r))
			}
		}
	}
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

// warnOnce logs a line once for key, until clear(key).
func (h *host) warnOnce(key, format string, args ...any) {
	h.watchMu.Lock()
	seen := h.warned[key]
	h.warned[key] = true
	h.watchMu.Unlock()
	if !seen {
		h.log.Printf(format, args...)
	}
}

func (h *host) clearWarning(key string) {
	h.watchMu.Lock()
	delete(h.warned, key)
	h.watchMu.Unlock()
}

// collect applies the outcome files of a folder and tells the extension. An
// outcome is saved in comments.json before its file goes: if it can't be
// saved the file stays and is read again at the next tick. The push comes
// after, and a lost one is sent again at the next watch (reconcile).
func (h *host) collect(folder string) {
	if err := checkStorage(folder); err != nil {
		h.warnOnce(folder, "outcomes of %s ignored: %v", folder, err)
		return
	}
	h.clearWarning(folder)
	files, _ := filepath.Glob(filepath.Join(outcomesDir(folder), "*.json"))
	if len(files) == 0 {
		return
	}
	sortByTime(files)
	h.outcomeMu.Lock()
	defer h.outcomeMu.Unlock()
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".json")
		if info, err := os.Lstat(f); err == nil && !info.Mode().IsRegular() {
			h.log.Printf("ignored outcome %s: not a plain file", f)
			if info.Mode()&os.ModeSymlink != 0 {
				os.Remove(f) // the link itself, never what it points to
			}
			continue
		}
		o, before, ok := readOutcome(f)
		if !ok {
			continue // half written: read it again next time
		}
		if !validID.MatchString(id) || !outcomeStatuses[o.Status] {
			h.log.Printf("ignored outcome %s: status %q is not working, done, answered or undone", f, o.Status)
			consume(f, before)
			continue
		}
		if o.Status != "done" || o.live() || (o.Preview != "" && h.previewData(folder, o.Preview) == "") {
			o.Preview = ""
		}
		fields := h.snapshotOutcome(folder, id, o.Status)
		r, err := h.apply(folder, id, o, fields)
		if err != nil {
			h.warnOnce(f, "outcome %s in %s not saved, kept for the next try: %v", id, folder, err)
			continue
		}
		h.clearWarning(f)
		consume(f, before)
		if r == nil { // not in comments.json: the extension may still have it
			r = record{"id": id, "status": o.Status, "reply": o.Reply}
			if o.Status == "done" {
				r["live"] = o.live()
				if o.Preview != "" {
					r["preview"] = o.Preview
				}
			}
		}
		h.pushOutcome(h.outcomeMessage(folder, r))
	}
}

// outcomeMessage is the push for a stored comment: its status and reply, with
// done its live and, when not live, its preview as a data URL.
func (h *host) outcomeMessage(folder string, r record) map[string]any {
	m := map[string]any{"type": "outcome", "folder": folder, "id": r["id"], "status": r["status"], "reply": r["reply"]}
	if r["status"] == "done" {
		live := r["live"] != false
		m["live"] = live
		if p, _ := r["preview"].(string); !live && p != "" {
			if data := h.previewData(folder, p); data != "" {
				m["preview"] = data
			}
		}
	}
	return m
}

// maxPushedReply is how much of a reply goes in a push that is too long with
// all of it (comments.json keeps it whole).
const maxPushedReply = 64 << 10

// pushOutcome sends an outcome; one over Chrome's 1 MB goes without its
// preview, then with a shorter reply, rather than not at all.
func (h *host) pushOutcome(m map[string]any) {
	err := h.push(m)
	if errors.Is(err, errTooLong) && m["preview"] != nil {
		h.log.Printf("outcome %v pushed without its preview: too long for the browser", m["id"])
		delete(m, "preview")
		err = h.push(m)
	}
	if reply, _ := m["reply"].(string); errors.Is(err, errTooLong) && len(reply) > maxPushedReply {
		h.log.Printf("outcome %v pushed with a shorter reply: too long for the browser", m["id"])
		m["reply"] = strings.ToValidUTF8(reply[:maxPushedReply], "") + " […]"
		h.push(m)
	}
}

// readOutcome parses an outcome file. ok is false when it can't be read yet,
// or when it is not a plain file (a link is never followed).
func readOutcome(f string) (o Outcome, before os.FileInfo, ok bool) {
	file, err := openNoFollow(f)
	if err != nil {
		return o, nil, false
	}
	defer file.Close()
	before, err = file.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return o, nil, false
	}
	data, err := io.ReadAll(file)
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
	after, err := os.Lstat(aside)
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

// apply saves the outcome, and the snapshot fields that go with it, in the
// stored comment and returns it; nil when the comment is not there. An error
// means nothing was saved.
func (h *host) apply(folder, id string, o Outcome, fields map[string]any) (record, error) {
	h.storeMu.Lock()
	defer h.storeMu.Unlock()
	items, err := loadRecords(folder)
	if err != nil {
		return nil, err
	}
	var found record
	for _, r := range items {
		if r["id"] != id {
			continue
		}
		undoing := undoPending(r) // done then means the agent could not undo it: the change stays as it is
		r["status"] = o.Status
		if o.Reply != nil {
			r["reply"] = *o.Reply
		}
		if o.Status == "done" && !undoing {
			r["live"] = o.live()
			delete(r, "preview")
			if o.Preview != "" {
				r["preview"] = o.Preview
			}
		}
		if o.Status != "working" {
			delete(r, "publishing") // published, or a question about it
		}
		setAll(r, fields)
		found = r
	}
	if found == nil {
		return nil, nil
	}
	if err := saveRecords(folder, items); err != nil {
		return nil, err
	}
	return found, nil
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
	if err := checkStorage(folder); err != nil {
		return refuse(err.Error())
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
		if info, err := os.Lstat(f); err == nil {
			times[f] = info.ModTime()
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return times[files[i]].Before(times[files[j]]) })
}
