package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

var errTooBig = errors.New("folder too big")

// shadowDir is the private repository that holds the snapshots of folder, in
// the user config folder (under HOME): ~/Library/Application Support/redpencil/
// snapshots/<hash of the path> on macOS.
func shadowDir(folder string) string {
	sum := sha256.Sum256([]byte(folder))
	return filepath.Join(filepath.Dir(registryPath()), "snapshots", hex.EncodeToString(sum[:8]))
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
// .gitignore files apply as well). It fails with errTooBig on huge folders.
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
	}
	left, err := scanFolder(folder)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# written by redpencil at each snapshot\n")
	for name := range skippedDirs {
		b.WriteString(name + "/\n")
	}
	for _, p := range left {
		b.WriteString(p + "\n")
	}
	tmp := filepath.Join(shadow, "info", "exclude.tmp")
	os.MkdirAll(filepath.Dir(tmp), 0o700)
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(shadow, "info", "exclude"))
}

// scanFolder walks folder the way a snapshot sees it and returns the exclude
// patterns for files too big to keep and for repositories nested in it. It
// stops with errTooBig as soon as the folder passes the limits.
func scanFolder(folder string) (left []string, err error) {
	files, total := 0, int64(0)
	err = filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if p == folder {
			return err
		}
		if err != nil {
			return nil // unreadable: git will skip it too
		}
		rel, _ := filepath.Rel(folder, p)
		rel = "/" + ignoreEscape(filepath.ToSlash(rel))
		if d.IsDir() {
			if skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
				left = append(left, rel+"/") // another repository: its own history
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Size() > maxSnapshotFileSize {
			left = append(left, rel)
			return nil
		}
		files++
		total += info.Size()
		if files > maxSnapshotFiles || total > maxSnapshotBytes {
			return errTooBig
		}
		return nil
	})
	if errors.Is(err, errTooBig) {
		err = fmt.Errorf("no snapshot, the folder is too big (over %d files or %d MB): undo will ask the agent",
			maxSnapshotFiles, maxSnapshotBytes>>20)
	}
	return left, err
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
	tree, _, ok, err = snapshotIndex(folder, false)
	return tree, ok, err
}

// snapshotIndex is snapshot; with keep it also returns the temporary index
// that holds the tree, for the caller to use and remove. Without keep the
// index becomes the shadow's own, so the next snapshot only reads the files
// that changed.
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
		own.Close()
		if err != nil {
			f.Close()
			os.Remove(index)
			return "", "", false, err
		}
		f.Close()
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

// diffTrees is the binary patch from a to b, with paths from the folder.
func diffTrees(folder, a, b string) ([]byte, error) {
	return runGit(folder, nil, nil, "diff", "--binary", "--full-index", "--no-ext-diff", "--no-textconv",
		"--no-color", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", a, b)
}

// snapshotOutcome keeps the snapshots of a comment as the agent reports:
// "before" when it starts working (the first time), "after" when done.
// It runs before the outcome is applied, so it sees the previous status.
func (h *host) snapshotOutcome(folder, id, status string) {
	if status != "working" && status != "done" {
		return
	}
	h.storeMu.Lock()
	prev, publishing := "", false
	if items, err := loadRecords(folder); err == nil {
		for _, r := range items {
			if r["id"] == id {
				prev, _ = r["status"].(string)
				publishing, _ = r["publishing"].(bool)
			}
		}
	}
	h.storeMu.Unlock()
	if publishing {
		return // a deploy, not a change: the snapshots of the change stay for undo
	}
	field := "after"
	if status == "working" {
		if prev == "working" {
			return // still the same piece of work
		}
		field = "before"
	}
	tree, ok, err := snapshot(folder)
	if err != nil {
		h.log.Printf("snapshot of %s for %s: %v", folder, id, err)
	}
	if !ok || err != nil {
		return
	}
	h.setFields(folder, []string{id}, map[string]any{field: tree})
}

// snapshotSent is the fallback "before" of comments being sent, in case the
// agent never says it is working; it also forgets an older "after".
func (h *host) snapshotSent(folder string, comments []Comment) {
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
	h.setFields(folder, ids, map[string]any{"before": tree, "after": nil})
}

// setFields sets (nil: removes) fields of the stored comments with ids.
func (h *host) setFields(folder string, ids []string, fields map[string]any) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	h.storeMu.Lock()
	defer h.storeMu.Unlock()
	items, err := loadRecords(folder)
	if err != nil {
		h.log.Printf("comments of %s: %v", folder, err)
		return
	}
	for _, r := range items {
		if id, _ := r["id"].(string); want[id] {
			for k, v := range fields {
				if v == nil {
					delete(r, k)
				} else {
					r[k] = v
				}
			}
		}
	}
	if err := saveRecords(folder, items); err != nil {
		h.log.Printf("comments of %s: %v", folder, err)
	}
}

// hostFields are stored fields only the host writes: a comment sent again
// from the browser keeps them.
var hostFields = []string{"before", "after", "live", "preview", "publishing"}

func keepHostFields(old, incoming record) {
	for _, k := range hostFields {
		if _, has := incoming[k]; !has {
			if v, ok := old[k]; ok {
				incoming[k] = v
			}
		}
	}
}
