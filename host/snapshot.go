package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Snapshots of the source folder, to undo the change made for one comment.
// They are git tree objects in a private repository of the host, one per
// folder (shadowDir), used with --work-tree on the folder: the same in a
// folder tracked by git, ignored by its repository or in no repository, and
// the user's repository (index, HEAD, branches, objects) is never touched.

const gitTimeout = 60 * time.Second

// Limits that keep a snapshot quick: bigger files are left out, and a folder
// with more files or bytes than this gets no snapshot (undo asks the agent).
var (
	maxSnapshotFiles          = 20000
	maxSnapshotFileSize int64 = 5 << 20
	maxSnapshotBytes    int64 = 500 << 20
)

// skippedDirs are never in a snapshot: version control, redpencil's own
// files, dependencies and caches.
var skippedDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true, ".review": true,
	"node_modules": true, "bower_components": true, "vendor": true,
	".venv": true, "venv": true, "__pycache__": true, ".cache": true,
	".next": true, ".nuxt": true, ".svelte-kit": true, ".turbo": true, ".parcel-cache": true,
}

// shadowDir is the private repository that holds the snapshots of folder, in
// the user config folder (under HOME): ~/Library/Application Support/redpencil/
// snapshots/<hash of the path> on macOS.
func shadowDir(folder string) string {
	sum := sha256.Sum256([]byte(folder))
	return filepath.Join(filepath.Dir(registryPath()), "snapshots", hex.EncodeToString(sum[:8]))
}

// shadowLocks has a mutex per folder: one snapshot or undo at a time uses its
// shadow repository (git init, info/exclude, the private index).
var shadowLocks sync.Map

func lockShadow(folder string) func() {
	m, _ := shadowLocks.LoadOrStore(folder, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// runGit runs git on the shadow repository of folder, from inside folder,
// with extra environment; it returns stdout, or an error with stderr.
func runGit(folder string, env []string, stdin io.Reader, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	full := append([]string{"--git-dir=" + shadowDir(folder), "--work-tree=" + folder}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = folder
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	cmd.Env = append(cmd.Env, env...)
	cmd.Stdin = stdin
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return out.Bytes(), fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	return out.Bytes(), nil
}

// prepareShadow creates the shadow repository of folder if needed and writes
// what the snapshot leaves out to its info/exclude (the folder's own
// .gitignore files apply as well). It fails on huge folders.
func prepareShadow(folder string) error {
	shadow := shadowDir(folder)
	if _, err := os.Stat(filepath.Join(shadow, "HEAD")); err != nil {
		if err := os.MkdirAll(filepath.Dir(shadow), 0o700); err != nil {
			return err
		}
		out, err := exec.Command("git", "init", "-q", "--bare", shadow).CombinedOutput()
		if err != nil {
			return fmt.Errorf("git init: %w: %s", err, strings.TrimSpace(string(out)))
		}
		if _, err := runGit(folder, nil, nil, "config", "core.autocrlf", "false"); err != nil {
			return err
		}
		os.WriteFile(filepath.Join(shadow, "redpencil-folder"), []byte(folder+"\n"), 0o600)
		os.WriteFile(filepath.Join(shadow, gcStamp), nil, 0o600) // the first gc a day later
	}
	// git lists the files to look at: first without the folders a snapshot
	// never has, then also without the files scanFolder leaves out
	if err := writeExclude(shadow, nil); err != nil {
		return err
	}
	left, err := scanFolder(folder)
	if err != nil {
		return err
	}
	return writeExclude(shadow, left)
}

// writeExclude writes the info/exclude of the shadow repository: skippedDirs
// and the patterns in left.
func writeExclude(shadow string, left []string) error {
	var b strings.Builder
	b.WriteString("# written by redpencil at each snapshot\n")
	for name := range skippedDirs {
		b.WriteString(name + "/\n")
	}
	for _, p := range left {
		b.WriteString(p + "\n")
	}
	info := filepath.Join(shadow, "info")
	os.MkdirAll(info, 0o700)
	tmp, err := os.CreateTemp(info, "exclude-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if _, err := tmp.WriteString(b.String()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(info, "exclude"))
}

// scanFolder looks at the files a snapshot would keep (git lists them: the
// ones in the shadow's index and the new ones the folder's .gitignore files
// and info/exclude don't leave out) and returns the exclude patterns for files
// too big to keep and for repositories nested in it. It stops with an error
// as soon as the folder passes the limits.
func scanFolder(folder string) (left []string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "--git-dir="+shadowDir(folder), "--work-tree="+folder,
		"ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = folder
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	files, total, tooBig := 0, int64(0), false
	r := bufio.NewReader(out)
	for {
		name, err := r.ReadString(0)
		if err != nil {
			break
		}
		name = strings.TrimSuffix(name, "\x00")
		rel := "/" + ignoreEscape(name)
		if strings.HasSuffix(name, "/") {
			left = append(left, rel) // another repository: its own history
			continue
		}
		info, err := os.Lstat(filepath.Join(folder, filepath.FromSlash(name)))
		if err != nil || !info.Mode().IsRegular() {
			continue // gone, or a link: nothing to count
		}
		if info.Size() > maxSnapshotFileSize {
			left = append(left, rel)
			continue
		}
		files++
		total += info.Size()
		if files > maxSnapshotFiles || total > maxSnapshotBytes {
			tooBig = true
			break
		}
	}
	if tooBig {
		cancel()
		cmd.Wait()
		return left, fmt.Errorf("no snapshot, the folder is too big (over %d files or %d MB): undo will ask the agent",
			maxSnapshotFiles, maxSnapshotBytes>>20)
	}
	if err := cmd.Wait(); err != nil {
		return left, fmt.Errorf("git ls-files: %w: %s", err, strings.TrimSpace(errOut.String()))
	}
	return left, nil
}

// Shadow repositories keep every snapshot ever taken: once a day at most,
// after a snapshot, a gc in the background drops the ones older than gcPrune
// that no comment uses. The trees in comments.json (and the shadow's index,
// the base of the next snapshot) get a ref refs/redpencil/<tree> first, so
// gc keeps them; the refs of comments that are gone go.
const gcStamp = "redpencil-gc"

var (
	gcEvery   = 24 * time.Hour
	gcPrune   = "2.weeks.ago"
	gcRunning sync.WaitGroup
)

// maybeGC starts the gc of the shadow of folder if the last one is a day old.
// The caller holds lockShadow(folder); the gc waits for it.
func maybeGC(folder string) {
	stamp := filepath.Join(shadowDir(folder), gcStamp)
	if info, err := os.Stat(stamp); err == nil && time.Since(info.ModTime()) < gcEvery {
		return
	}
	if os.WriteFile(stamp, nil, 0o600) != nil {
		return
	}
	gcRunning.Add(1)
	go func() {
		defer gcRunning.Done()
		defer lockShadow(folder)()
		gcShadow(folder)
	}()
}

// gcShadow writes the refs of the snapshots in use and runs git gc on the
// shadow of folder. The caller holds lockShadow(folder).
func gcShadow(folder string) error {
	items, err := loadRecords(folder)
	if err != nil {
		return err // without the list, nothing is known to be unused
	}
	shadow := shadowDir(folder)
	var keep []string
	for _, r := range items {
		for _, k := range []string{"before", "after"} {
			if s, _ := r[k].(string); validTree(s) {
				keep = append(keep, s)
			}
		}
	}
	if index := filepath.Join(shadow, "index"); fileExists(index) {
		out, err := runGit(folder, []string{"GIT_INDEX_FILE=" + index}, nil, "write-tree")
		if err != nil {
			return err
		}
		keep = append(keep, strings.TrimSpace(string(out)))
	}
	// only the trees still there (a ref to a missing object fails)
	want := map[string]bool{}
	if len(keep) > 0 {
		out, err := runGit(folder, nil, strings.NewReader(strings.Join(keep, "\n")+"\n"), "cat-file", "--batch-check")
		if err != nil {
			return err
		}
		for _, l := range strings.Split(string(out), "\n") {
			if f := strings.Fields(l); len(f) == 3 && f[1] == "tree" {
				want[f[0]] = true
			}
		}
	}
	out, err := runGit(folder, nil, nil, "for-each-ref", "--format=%(refname)", "refs/redpencil/")
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, ref := range strings.Fields(string(out)) {
		id := strings.TrimPrefix(ref, "refs/redpencil/")
		if want[id] {
			delete(want, id)
		} else {
			b.WriteString("delete " + ref + "\n")
		}
	}
	for id := range want {
		b.WriteString("create refs/redpencil/" + id + " " + id + "\n")
	}
	if b.Len() > 0 {
		if _, err := runGit(folder, nil, strings.NewReader(b.String()), "update-ref", "--stdin"); err != nil {
			return err
		}
	}
	_, err = runGit(folder, nil, nil, "gc", "--quiet", "--prune="+gcPrune)
	return err
}

// ignoreEscape makes a path match itself only in a .gitignore pattern.
func ignoreEscape(p string) string {
	var b strings.Builder
	for i, r := range p {
		if strings.ContainsRune(`\*?[`, r) || (r == ' ' && i == len(p)-1) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// snapshot writes the files of folder as they are now (without what is left
// out, see prepareShadow) to a tree object and returns its id. ok is false
// when there is none: git is missing, or the folder is too big (with err).
func snapshot(folder string) (tree string, ok bool, err error) {
	defer lockShadow(folder)()
	tree, _, ok, err = snapshotIndex(folder, false)
	if ok && err == nil {
		maybeGC(folder)
	}
	return tree, ok, err
}

// snapshotIndex is snapshot; with keep it also returns the temporary index
// that holds the tree, for the caller to use and remove. Without keep the
// index becomes the shadow's own, so the next snapshot only reads the files
// that changed. The caller holds lockShadow(folder).
func snapshotIndex(folder string, keep bool) (tree, index string, ok bool, err error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", "", false, nil
	}
	if err := prepareShadow(folder); err != nil {
		return "", "", false, err
	}
	shadow := shadowDir(folder)
	f, err := os.CreateTemp(shadow, "index-*")
	if err != nil {
		return "", "", false, err
	}
	index = f.Name()
	if own, err := os.Open(filepath.Join(shadow, "index")); err == nil {
		_, err = io.Copy(f, own)
		info, statErr := own.Stat()
		own.Close()
		if err != nil {
			f.Close()
			os.Remove(index)
			return "", "", false, err
		}
		f.Close()
		// git trusts a file's stat only if it is older than the index: a
		// copy as new as now would hide a change made in the same second
		if statErr == nil {
			os.Chtimes(index, info.ModTime(), info.ModTime())
		}
	} else {
		f.Close()
		os.Remove(index) // git makes it; an empty file is not an index
	}
	defer func() {
		if err != nil {
			os.Remove(index)
			index = ""
		} else if !keep {
			if os.Rename(index, filepath.Join(shadow, "index")) != nil {
				os.Remove(index)
			}
			index = ""
		}
	}()
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err = runGit(folder, env, nil, "add", "-A"); err != nil {
		return "", index, false, err
	}
	out, err := runGit(folder, env, nil, "write-tree")
	if err != nil {
		return "", index, false, err
	}
	return strings.TrimSpace(string(out)), index, true, nil
}

// treePattern is a git object id: sha-1 or sha-256.
var treePattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// validTree says if s is a tree id: before and after are read back from
// comments.json, and anything else must never reach git (as an option).
func validTree(s string) bool { return treePattern.MatchString(s) }

// diffTrees is the binary patch from a to b, with paths from the folder.
func diffTrees(folder, a, b string) ([]byte, error) {
	if !validTree(a) || !validTree(b) {
		return nil, fmt.Errorf("git diff: %q and %q are not both tree ids", a, b)
	}
	return runGit(folder, nil, nil, "diff", "--binary", "--full-index", "--no-ext-diff", "--no-textconv",
		"--no-color", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", "--end-of-options", a, b)
}

// now is the time recorded with snapshots and undos: when the folder may have
// changed for a comment (see busyBetween in undo.go).
func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// undoPending says the agent was asked to undo the change of a stored comment
// and has not answered yet.
func undoPending(r record) bool {
	_, asked := r["undoAt"]
	_, answered := r["undoEndAt"]
	return asked && !answered
}

// snapshotOutcome returns the fields an outcome of the agent sets besides its
// status: "before" when it starts working, if there is none from the send;
// "after" when done; endedAt when it stops working on the comment. It reads
// the comment as it is before the outcome. Nothing while publishing (a deploy,
// not a change: the snapshots of the change stay for undo), and only undoEndAt
// for the answer to an undo asked of the agent.
func (h *host) snapshotOutcome(folder, id, status string) map[string]any {
	h.storeMu.Lock()
	var rec record
	if items, err := loadRecords(folder); err == nil {
		for _, r := range items {
			if r["id"] == id {
				rec = r
			}
		}
	}
	h.storeMu.Unlock()
	if rec == nil {
		return nil
	}
	if publishing, _ := rec["publishing"].(bool); publishing {
		return nil
	}
	if undoPending(rec) {
		if status == "working" {
			return nil
		}
		return map[string]any{"undoEndAt": now()}
	}
	switch status {
	case "working":
		if b, _ := rec["before"].(string); validTree(b) {
			return nil // taken at send: the folder as the agent found it
		}
		at := now()
		if tree := h.takeSnapshot(folder, id); tree != "" {
			return map[string]any{"before": tree, "beforeAt": at}
		}
	case "done":
		if tree := h.takeSnapshot(folder, id); tree != "" {
			return map[string]any{"after": tree, "endedAt": now()}
		}
		return map[string]any{"after": nil, "endedAt": now()}
	case "answered", "undone":
		return map[string]any{"endedAt": now()}
	}
	return nil
}

// takeSnapshot is snapshot, with failures in the log: "" when there is none.
func (h *host) takeSnapshot(folder, id string) string {
	tree, ok, err := snapshot(folder)
	if err != nil {
		h.log.Printf("snapshot of %s for %s: %v", folder, id, err)
	}
	if !ok || err != nil {
		return ""
	}
	return tree
}

// snapshotSent is the "before" of comments being sent: the folder as the
// agent will find it. It also forgets an older "after".
func (h *host) snapshotSent(folder string, comments []Comment) {
	at := now()
	tree, ok, err := snapshot(folder)
	if err != nil {
		h.log.Printf("snapshot of %s: %v", folder, err)
	}
	if !ok || err != nil {
		return
	}
	ids := make([]string, len(comments))
	for i, c := range comments {
		ids[i] = c.ID
	}
	h.setFields(folder, ids, map[string]any{"before": tree, "beforeAt": at, "after": nil, "endedAt": nil})
}

// setAll sets (nil: removes) fields of a record.
func setAll(r record, fields map[string]any) {
	for k, v := range fields {
		if v == nil {
			delete(r, k)
		} else {
			r[k] = v
		}
	}
}

// setFields sets (nil: removes) fields of the stored comments with ids.
func (h *host) setFields(folder string, ids []string, fields map[string]any) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	h.updateRecords(folder, func(r record) bool {
		id, _ := r["id"].(string)
		if want[id] {
			setAll(r, fields)
		}
		return want[id]
	})
}

// updateRecords changes the stored comments of folder with fn, which says if
// it changed one, and saves them if it did.
func (h *host) updateRecords(folder string, fn func(r record) bool) error {
	h.storeMu.Lock()
	defer h.storeMu.Unlock()
	items, err := loadRecords(folder)
	if err != nil {
		h.log.Printf("comments of %s: %v", folder, err)
		return err
	}
	changed := false
	for _, r := range items {
		if fn(r) {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := saveRecords(folder, items); err != nil {
		h.log.Printf("comments of %s: %v", folder, err)
		return err
	}
	return nil
}

// hostFields are stored fields only the host writes: a comment sent again
// from the browser keeps them.
var hostFields = []string{"before", "after", "live", "preview", "publishing",
	"beforeAt", "endedAt", "undoAt", "undoEndAt"}

func keepHostFields(old, incoming record) {
	for _, k := range hostFields {
		if _, has := incoming[k]; !has {
			if v, ok := old[k]; ok {
				incoming[k] = v
			}
		}
	}
}
