package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// hasObject says if the shadow repository of folder has the object id.
func hasObject(folder, id string) bool {
	return exec.Command("git", "--git-dir="+shadowDir(folder), "cat-file", "-e", id).Run() == nil
}

func TestSnapshotCountsOnlyWhatItKeeps(t *testing.T) {
	setup(t)
	old := maxSnapshotFiles
	maxSnapshotFiles = 5
	t.Cleanup(func() { maxSnapshotFiles = old })
	folder := t.TempDir()
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Hi</h1>\n")
	writeFile(t, filepath.Join(folder, ".gitignore"), "build/\n*.log\n")
	for i := 0; i < 10; i++ { // a big build output the folder's .gitignore leaves out
		writeFile(t, filepath.Join(folder, "build", fmt.Sprintf("%d.js", i)), "x\n")
		writeFile(t, filepath.Join(folder, fmt.Sprintf("%d.log", i)), "x\n")
	}
	writeFile(t, filepath.Join(folder, "nested", "a.txt"), "nested\n")
	git(t, filepath.Join(folder, "nested"), "init", "-q")
	tree, ok, err := snapshot(folder)
	if err != nil || !ok {
		t.Fatalf("snapshot: %v %v", ok, err)
	}
	out, err := exec.Command("git", "--git-dir="+shadowDir(folder), "ls-tree", "-r", "--name-only", tree).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(out); got != ".gitignore\nindex.html\n" {
		t.Fatalf("snapshot files: %q", got)
	}
}

func TestShadowGCKeepsTheSnapshotsOfComments(t *testing.T) {
	setup(t)
	old := gcPrune
	gcPrune = "now"
	t.Cleanup(func() { gcPrune = old })
	folder := t.TempDir()
	snap := func(text string) string {
		writeFile(t, filepath.Join(folder, "index.html"), text)
		tree, ok, err := snapshot(folder)
		if err != nil || !ok {
			t.Fatalf("snapshot: %v %v", ok, err)
		}
		return tree
	}
	kept := snap("<h1>Kept</h1>\n")
	lost := snap("<h1>Lost</h1>\n")
	last := snap("<h1>Last</h1>\n") // in the shadow's index: the next snapshot builds on it
	writeFile(t, filepath.Join(folder, ".review", "comments.json"),
		fmt.Sprintf(`[{"id": "aaaa1111", "before": %q, "after": "not a tree"}]`, kept))
	if err := gcShadow(folder); err != nil {
		t.Fatal(err)
	}
	if !hasObject(folder, kept) || !hasObject(folder, last) {
		t.Fatal("a snapshot in use was pruned")
	}
	if hasObject(folder, lost) {
		t.Fatal("a snapshot nobody uses was kept")
	}
	// the comment goes: so does what kept its snapshot
	writeFile(t, filepath.Join(folder, ".review", "comments.json"), "[]")
	if err := gcShadow(folder); err != nil {
		t.Fatal(err)
	}
	if hasObject(folder, kept) {
		t.Fatal("the snapshot of a deleted comment was kept")
	}
	if tree := snap("<h1>Again</h1>\n"); !hasObject(folder, tree) {
		t.Fatal("snapshots work after a gc")
	}
}

func TestShadowGCRunsAtMostOnceADay(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Hi</h1>\n")
	if _, _, err := snapshot(folder); err != nil {
		t.Fatal(err)
	}
	stamp := filepath.Join(shadowDir(folder), "redpencil-gc")
	info, err := os.Stat(stamp)
	if err != nil {
		t.Fatalf("a new shadow is stamped (its first gc a day later): %v", err)
	}
	first := info.ModTime()
	snapshot(folder)
	gcRunning.Wait()
	if info, _ := os.Stat(stamp); !info.ModTime().Equal(first) {
		t.Fatal("gc ran again the same day")
	}
	dayAgo := time.Now().Add(-25 * time.Hour)
	os.Chtimes(stamp, dayAgo, dayAgo)
	writeFile(t, filepath.Join(folder, ".review", "comments.json"), "[]")
	snapshot(folder)
	gcRunning.Wait()
	if info, _ := os.Stat(stamp); !info.ModTime().After(dayAgo.Add(time.Hour)) {
		t.Fatal("gc didn't run after a day")
	}
}
