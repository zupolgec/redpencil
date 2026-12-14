package main

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A folder's index.html goes through the same checks as any other file: a
// link to a file outside the folder, or to a hidden one, is not served.
func TestServeFolderIndexIsChecked(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	outside := filepath.Join(t.TempDir(), "passwd")
	writeFile(t, outside, "secret outside")
	os.Remove(filepath.Join(dir, "index.html"))
	if err := os.Symlink(outside, filepath.Join(dir, "index.html")); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "docs", "index.html"))
	if err := os.Symlink(filepath.Join("..", "sub", ".env"), filepath.Join(dir, "docs", "index.html")); err != nil {
		t.Fatal(err)
	}
	o, _, _ := serveInProcess(t, dir, "/", nil, time.Minute)
	for _, p := range []string{"/", "/docs/", "/index.html", "/docs/index.html"} {
		if code, body, _ := get(t, o+p, ""); code != 404 || strings.Contains(body, "secret") || strings.Contains(body, "KEY") {
			t.Errorf("%s: want 404, got %d %q", p, code, body)
		}
	}
}

// /__redpencil is JSON whatever the folder is called.
func TestServeInfoIsValidJSON(t *testing.T) {
	setupServe(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "a\x7f\"b\\c 😀  ")
	writeFile(t, filepath.Join(dir, "index.html"), "x")
	o, _, _ := serveInProcess(t, dir, "/", nil, time.Minute)
	_, body, _ := get(t, o+"/__redpencil", "")
	var info struct {
		Folder string `json:"folder"`
		PID    int    `json:"pid"`
	}
	if err := json.Unmarshal([]byte(body), &info); err != nil || info.Folder != dir || info.PID != os.Getpid() {
		t.Fatalf("not valid JSON (%v): %q", err, body)
	}
}

// before/after come from comments.json, which anybody with the folder can
// edit: they never reach git as options.
func TestUndoRefusesForgedTrees(t *testing.T) {
	fake := setup(t)
	folder := t.TempDir()
	pwned := filepath.Join(t.TempDir(), "pwned")
	c := startHost(t, 20*time.Millisecond)
	writeFile(t, filepath.Join(folder, "index.html"), "x")
	if _, _, err := snapshot(folder); err != nil { // a shadow repository: git runs for real
		t.Fatal(err)
	}
	for _, forged := range [][2]string{
		{"--output=" + pwned, "--output=" + pwned},
		{"HEAD", "--output=" + pwned},
		{"--output=" + pwned, "4b825dc642cb6eb9a060e54bf8d69288fbee4904"},
	} {
		recs := []map[string]any{{"id": "aaaa1111", "text": "x", "status": "done", "thread": "t-old",
			"before": forged[0], "after": forged[1]}}
		data, _ := json.Marshal(recs)
		writeFile(t, filepath.Join(folder, ".review", "comments.json"), string(data))
		os.Remove(filepath.Join(fake, "argv-send"))
		r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
		if _, err := os.Stat(pwned); err == nil {
			t.Fatalf("%v: git wrote a file of the comment's choosing", forged)
		}
		if r["asked"] != true { // no usable snapshots: the agent is asked
			t.Fatalf("%v: %v", forged, r)
		}
	}
	if err := func() error { _, err := diffTrees(folder, "--output="+pwned, "HEAD"); return err }(); err == nil {
		t.Fatal("diffTrees must refuse what is not a tree id")
	}
}

// Thread ids reach t3 as arguments: one that looks like an option, from the
// extension or from comments.json, is refused before t3 runs.
func TestThreadIDsAreChecked(t *testing.T) {
	for id, ok := range map[string]bool{
		"6a141c33-0e83-4887-844b-9073162bacae": true, "t-old": true, "th1": true, "new1": true,
		"mcp:19e05777-a309-4781-9728-3524cdc68b69": true, // threads started from T3's MCP tools
		":x": false,
		"":   false, "-x": false, "--base-dir=/tmp/x": false, "a b": false, "a/b": false, "a\nb": false,
		strings.Repeat("a", 200): false,
	} {
		if validThread(id) != ok {
			t.Errorf("validThread(%q) = %v", id, !ok)
		}
	}

	fake := setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	bad := "--base-dir=" + t.TempDir()
	c.fail(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": bad, "comments": []any{comment("aaaa1111", "/", "Uno")}})
	if _, err := os.Stat(filepath.Join(fake, "argv-send")); err == nil {
		t.Fatal("send: t3 must not run with a bad thread")
	}

	// stored by someone else in comments.json: undo and publish refuse it too
	recs := []map[string]any{
		{"id": "aaaa1111", "text": "x", "status": "done", "thread": bad},
		{"id": "bbbb2222", "text": "y", "status": "done", "live": false, "thread": bad},
	}
	data, _ := json.Marshal(recs)
	writeFile(t, filepath.Join(folder, ".review", "comments.json"), string(data))
	c.fail(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
	c.fail(map[string]any{"type": "publish", "folder": folder, "origin": "https://sito.test", "ids": []any{"bbbb2222"}})
	c.fail(map[string]any{"type": "publish", "folder": folder, "origin": "https://sito.test", "ids": []any{"bbbb2222"},
		"thread": "-h"})
	if _, err := os.Stat(filepath.Join(fake, "argv-send")); err == nil {
		t.Fatal("undo/publish: t3 must not run with a bad thread")
	}

	// a thread id t3 answers with is checked as well
	os.WriteFile(filepath.Join(fake, "t3"), []byte("#!/bin/sh\necho '{\"threadId\":\"--evil\"}'\n"), 0o755)
	c.fail(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"comments": []any{comment("cccc3333", "/", "Tre")}})
}

func TestOpenRefusesABadThread(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	port := freePort(t)
	if err := openReview([]string{dir, "--no-browser", "--port", strconv.Itoa(port), "--thread", "--x"}, io.Discard); err == nil {
		closeReview([]string{dir}, io.Discard)
		t.Fatal("open must refuse a thread that is not an id")
	}
}

// symlinkReview makes .review/<rel> (or .review itself, rel "") a link to a
// fresh folder outside and returns that folder.
func symlinkReview(t *testing.T, folder, rel string) string {
	t.Helper()
	outside := t.TempDir()
	link := filepath.Join(folder, ".review", rel)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	return outside
}

func empty(t *testing.T, dir string) bool {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries) == 0
}

// The review storage of a folder never goes through a symbolic link: the host
// would write, rename or delete files elsewhere.
func TestReviewStorageRefusesLinks(t *testing.T) {
	t.Run(".review", func(t *testing.T) {
		setup(t)
		folder := t.TempDir()
		outside := symlinkReview(t, folder, "")
		c := startHost(t, 20*time.Millisecond)
		c.fail(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
			"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno")}})
		if !empty(t, outside) {
			t.Fatal("nothing may be written through .review")
		}
	})
	t.Run("comments.json", func(t *testing.T) {
		setup(t)
		folder := t.TempDir()
		target := filepath.Join(t.TempDir(), "other.json")
		writeFile(t, target, "[]")
		os.MkdirAll(filepath.Join(folder, ".review"), 0o755)
		os.Symlink(target, filepath.Join(folder, ".review", "comments.json"))
		c := startHost(t, 20*time.Millisecond)
		c.fail(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
			"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno")}})
		if got := readText(t, target); got != "[]" {
			t.Fatalf("written through the link: %q", got)
		}
	})
	t.Run("shots", func(t *testing.T) {
		setup(t)
		folder := t.TempDir()
		outside := symlinkReview(t, folder, "shots")
		c := startHost(t, 20*time.Millisecond)
		cm := comment("aaaa1111", "/", "Uno")
		cm["shot"] = pngPrefix + tinyPNG
		c.fail(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
			"thread": "t-old", "comments": []any{cm}})
		if !empty(t, outside) {
			t.Fatal("no screenshot may be written through .review/shots")
		}
	})
	t.Run("outcomes", func(t *testing.T) {
		setup(t)
		folder := t.TempDir()
		c := startHost(t, 20*time.Millisecond)
		c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
			"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno")}})
		outside := symlinkReview(t, folder, "outcomes")
		victim := filepath.Join(outside, "aaaa1111.json")
		writeFile(t, victim, `{"status": "done", "reply": "x"}`)
		c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
		time.Sleep(200 * time.Millisecond)
		if _, err := os.Stat(victim); err != nil {
			t.Fatal("a file reached through .review/outcomes must not be removed")
		}
		if s := storedComment(t, folder, "aaaa1111"); s["status"] != "sent" {
			t.Fatalf("an outcome through a link must be ignored: %v", s)
		}
	})
	t.Run("outcome file", func(t *testing.T) {
		setup(t)
		folder := t.TempDir()
		c := startHost(t, 20*time.Millisecond)
		c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
			"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno")}})
		victim := filepath.Join(t.TempDir(), "keep.json")
		writeFile(t, victim, `{"status": "done", "reply": "x"}`)
		os.MkdirAll(outcomesDir(folder), 0o755)
		os.Symlink(victim, filepath.Join(outcomesDir(folder), "aaaa1111.json"))
		c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
		time.Sleep(200 * time.Millisecond)
		if got := readText(t, victim); !strings.Contains(got, "done") {
			t.Fatal("the target of a link must stay as it is")
		}
		if s := storedComment(t, folder, "aaaa1111"); s["status"] != "sent" {
			t.Fatalf("an outcome that is a link must be ignored: %v", s)
		}
	})
	t.Run("previews", func(t *testing.T) {
		setup(t)
		folder := t.TempDir()
		c := startHost(t, 20*time.Millisecond)
		c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
			"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno")}})
		outside := symlinkReview(t, folder, "previews")
		writeFile(t, filepath.Join(outside, "aaaa1111.png"), "png")
		if h := (&host{log: log.New(io.Discard, "", 0)}); h.previewData(folder, ".review/previews/aaaa1111.png") != "" {
			t.Fatal("a preview through a link must be refused")
		}
		c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
		writeFile(t, filepath.Join(outcomesDir(folder), "aaaa1111.json"),
			`{"status": "done", "live": false, "preview": ".review/previews/aaaa1111.png"}`)
		time.Sleep(200 * time.Millisecond)
		if len(c.messages) > 0 {
			t.Fatalf("nothing may be pushed from a folder with linked storage: %v", <-c.messages)
		}
		if s := storedComment(t, folder, "aaaa1111"); s["status"] != "sent" {
			t.Fatalf("stored: %v", s)
		}
	})
}
