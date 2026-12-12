package main

import (
	"encoding/base64"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// An outcome that can't be saved in comments.json stays in its file, and is
// applied and pushed once it can.
func TestOutcomeStaysWhenItCantBeSaved(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno")}})
	review := filepath.Join(folder, ".review")
	outcome := filepath.Join(review, "outcomes", "aaaa1111.json")
	writeFile(t, outcome+".tmp", `{"status": "done", "reply": "Fatto."}`)
	os.Chmod(review, 0o555) // comments.json can't be replaced
	t.Cleanup(func() { os.Chmod(review, 0o755) })
	os.Rename(outcome+".tmp", outcome)
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(outcome); err != nil {
		t.Fatal("an outcome that could not be saved must stay for the next try")
	}
	for _, p := range c.pushes {
		if p["type"] == "outcome" {
			t.Fatalf("nothing to push before it is saved: %v", p)
		}
	}
	os.Chmod(review, 0o755)
	if o := c.outcome(); o["status"] != "done" || o["reply"] != "Fatto." {
		t.Fatalf("outcome: %v", o)
	}
	waitGone(t, outcome)
	if s := storedComment(t, folder, "aaaa1111"); s["status"] != "done" {
		t.Fatalf("stored: %v", s)
	}
}

// Only the agent's statuses are outcomes: anything else is logged, removed
// and never pushed or stored.
func TestOutcomeStatusIsChecked(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno"), comment("bbbb2222", "/", "Due")}})
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
	bad := filepath.Join(folder, ".review", "outcomes", "aaaa1111.json")
	for _, status := range []string{"saved", "sent", "deleted"} {
		writeFile(t, bad, `{"status": "`+status+`"}`)
		waitGone(t, bad)
	}
	writeFile(t, filepath.Join(folder, ".review", "outcomes", "bbbb2222.json"), `{"status": "answered", "reply": "Sì."}`)
	if o := c.outcome(); o["id"] != "bbbb2222" {
		t.Fatalf("only valid outcomes are pushed: %v", o)
	}
	if s := storedComment(t, folder, "aaaa1111"); s["status"] != "sent" {
		t.Fatalf("stored: %v", s)
	}
}

// Chrome takes at most 1 MB per message from the host: an outcome that would
// be bigger goes without its preview instead of not at all.
func TestOutcomeTooBigGoesWithoutPreview(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	big := make([]byte, maxPreview-100)
	copy(big, func() []byte { b, _ := base64.StdEncoding.DecodeString(tinyPNG); return b }())
	writeFile(t, filepath.Join(folder, ".review", "previews", "aaaa1111.png"), string(big))
	reply := strings.Repeat("Long reply. ", 20000) // 240 KB
	o := doneNotLive(t, c, folder, "aaaa1111",
		`{"status": "done", "live": false, "preview": ".review/previews/aaaa1111.png", "reply": "`+reply+`"}`)
	if o["status"] != "done" || o["live"] != false || o["reply"] != reply {
		t.Fatalf("outcome: %v", o["status"])
	}
	if o["preview"] != nil {
		t.Fatal("the preview does not fit with this reply")
	}
	if s := storedComment(t, folder, "aaaa1111"); s["preview"] != ".review/previews/aaaa1111.png" {
		t.Fatalf("the preview stays in comments.json: %v", s["preview"])
	}
}

type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// An outcome applied while its push is lost (the extension went away) comes
// back when the extension watches again and says what it still waits for.
func TestWatchSendsWhatTheExtensionMissed(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno"), comment("bbbb2222", "/", "Due"),
			comment("cccc3333", "/", "Tre")}})
	png, _ := base64.StdEncoding.DecodeString(tinyPNG)
	writeFile(t, filepath.Join(folder, ".review", "previews", "bbbb2222.png"), string(png))
	writeFile(t, filepath.Join(folder, ".review", "outcomes", "aaaa1111.json"), `{"status": "done", "reply": "Fatto."}`)
	writeFile(t, filepath.Join(folder, ".review", "outcomes", "bbbb2222.json"),
		`{"status": "done", "live": false, "preview": ".review/previews/bbbb2222.png", "reply": "Da pubblicare."}`)
	gone := newHost(brokenPipe{}, log.New(io.Discard, "", 0))
	gone.collect(folder) // applied, then the push fails
	if s := storedComment(t, folder, "aaaa1111"); s["status"] != "done" {
		t.Fatalf("stored: %v", s)
	}

	r := c.ok(map[string]any{"type": "watch", "folders": []any{folder}, "pending": []any{
		map[string]any{"folder": folder, "id": "aaaa1111", "status": "sent"},
		map[string]any{"folder": folder, "id": "bbbb2222", "status": "working"},
		map[string]any{"folder": folder, "id": "cccc3333", "status": "sent"},      // nothing new
		map[string]any{"folder": t.TempDir(), "id": "aaaa1111", "status": "sent"}, // not watched
	}})
	if r["ok"] != true {
		t.Fatalf("watch: %v", r)
	}
	got := map[string]map[string]any{}
	for _, p := range c.pushes {
		if p["type"] == "outcome" {
			got[p["id"].(string)] = p
		}
	}
	if len(got) != 2 {
		t.Fatalf("pushes: %v", c.pushes)
	}
	if a := got["aaaa1111"]; a["folder"] != folder || a["status"] != "done" || a["reply"] != "Fatto." || a["live"] != true {
		t.Fatalf("aaaa1111: %v", a)
	}
	if b := got["bbbb2222"]; b["live"] != false || b["preview"] != "data:image/png;base64,"+tinyPNG || b["reply"] != "Da pubblicare." {
		t.Fatalf("bbbb2222: %v", b)
	}
}

// The agent may pick up the publish request before t3 returns: its outcome
// is never overwritten by "publishing".
func TestPublishKeepsAFastOutcome(t *testing.T) {
	fake := setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	doneNotLive(t, c, folder, "aaaa1111", `{"status": "done", "live": false, "reply": "Bigger now."}`)
	slow := filepath.Join(fake, "t3-fast")
	writeFile(t, slow, `#!/bin/sh
cat > /dev/null
printf '%s' '{"status": "done", "live": true, "reply": "Published."}' > "$FAST_OUTCOME.tmp"
mv "$FAST_OUTCOME.tmp" "$FAST_OUTCOME"
sleep 0.5
`)
	os.Chmod(slow, 0o755)
	t.Setenv("REDPENCIL_T3", slow)
	t.Setenv("FAST_OUTCOME", filepath.Join(folder, ".review", "outcomes", "aaaa1111.json"))
	c.ok(map[string]any{"type": "publish", "folder": folder, "origin": "https://boxe.example.com",
		"thread": "t-old", "ids": []any{"aaaa1111"}})
	s := storedComment(t, folder, "aaaa1111")
	if s["status"] != "done" || s["live"] != true || s["publishing"] != nil {
		t.Fatalf("the agent's outcome must stay: %v", s)
	}
}

// A publish that can't reach the agent leaves the change waiting as it was.
func TestPublishFailureLeavesItWaiting(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	doneNotLive(t, c, folder, "aaaa1111", `{"status": "done", "live": false, "reply": "Bigger now."}`)
	t.Setenv("REDPENCIL_T3", "/bin/false")
	c.fail(map[string]any{"type": "publish", "folder": folder, "origin": "https://boxe.example.com",
		"thread": "t-old", "ids": []any{"aaaa1111"}})
	s := storedComment(t, folder, "aaaa1111")
	if s["status"] != "done" || s["live"] != false || s["publishing"] != nil {
		t.Fatalf("still waiting to be published: %v", s)
	}
}

// A change the snapshots can't see (here a file over the size limit) makes an
// empty patch: undo must not claim it put anything back.
func TestUndoOfAnUnseenChangeAsksTheAgent(t *testing.T) {
	fake := setup(t)
	old := maxSnapshotFileSize
	maxSnapshotFileSize = 50
	t.Cleanup(func() { maxSnapshotFileSize = old })
	folder := t.TempDir()
	writeFile(t, filepath.Join(folder, "small.txt"), "small\n")
	writeFile(t, filepath.Join(folder, "big.txt"), strings.Repeat("old line\n", 20))
	c := startHost(t, 20*time.Millisecond)
	sendAndWork(t, c, folder, "aaaa1111", func() {
		writeFile(t, filepath.Join(folder, "big.txt"), strings.Repeat("new line\n", 20))
	})
	r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
	if r["undone"] != false || r["asked"] != true {
		t.Fatalf("undo: %v", r)
	}
	if s := storedComment(t, folder, "aaaa1111"); s["status"] != "done" {
		t.Fatalf("still done until the agent says so: %v", s)
	}
	if !strings.Contains(readText(t, filepath.Join(fake, "stdin-send")), "Undo your change for comment aaaa1111") {
		t.Fatal("the agent should be asked")
	}
}

// "before" is the folder when the comment was sent: an agent that edits
// before saying working does not move it.
func TestBeforeIsTakenAtSend(t *testing.T) {
	setup(t)
	_, folder := gitRepo(t)
	c := startHost(t, 20*time.Millisecond)
	original := readText(t, filepath.Join(folder, "index.html"))
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Shorter title")}})
	before := storedComment(t, folder, "aaaa1111")["before"]
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
	outcome := filepath.Join(folder, ".review", "outcomes", "aaaa1111.json")
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title</h1>\n<p>Body</p>\n") // edits first
	writeFile(t, outcome, `{"status": "working"}`)
	c.outcome()
	if got := storedComment(t, folder, "aaaa1111")["before"]; got != before {
		t.Fatalf("working moved before: %v, was %v", got, before)
	}
	writeFile(t, outcome, `{"status": "done", "reply": "Shortened."}`)
	c.outcome()
	if r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"}); r["undone"] != true {
		t.Fatalf("undo: %v", r)
	}
	if got := readText(t, filepath.Join(folder, "index.html")); got != original {
		t.Fatalf("index.html: %q", got)
	}
}

// When the agent is asked to undo and answers done (it couldn't), the change
// stays as it was: snapshots, live and preview untouched.
func TestUndoRefusedByTheAgentKeepsTheChange(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Old</h1>\n")
	png, _ := base64.StdEncoding.DecodeString(tinyPNG)
	writeFile(t, filepath.Join(folder, ".review", "previews", "aaaa1111.png"), string(png))
	c := startHost(t, 20*time.Millisecond)
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://boxe.example.com",
		"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Bigger title")}})
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
	outcome := filepath.Join(folder, ".review", "outcomes", "aaaa1111.json")
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>New</h1>\n")
	writeFile(t, outcome, `{"status": "done", "live": false, "preview": ".review/previews/aaaa1111.png", "reply": "Bigger."}`)
	c.outcome()
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Newer</h1>\n") // the same line again
	stored := storedComment(t, folder, "aaaa1111")
	if r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"}); r["asked"] != true {
		t.Fatalf("undo: %v", r)
	}
	writeFile(t, outcome, `{"status": "working"}`)
	c.outcome()
	writeFile(t, outcome, `{"status": "done", "reply": "Can't: the title changed again."}`)
	o := c.outcome()
	if o["status"] != "done" || o["live"] != false || o["preview"] != "data:image/png;base64,"+tinyPNG {
		t.Fatalf("the change is still waiting to be published: %v", o)
	}
	s := storedComment(t, folder, "aaaa1111")
	if s["live"] != false || s["preview"] != ".review/previews/aaaa1111.png" ||
		s["before"] != stored["before"] || s["after"] != stored["after"] {
		t.Fatalf("stored: %v\nwas: %v", s, stored)
	}
}

// Two comments worked on at the same time in one folder: the snapshots of one
// hold the other's change too, so undo asks the agent instead of reverting
// both.
func TestUndoWithAnotherCommentInFlightAsksTheAgent(t *testing.T) {
	fake := setup(t)
	_, folder := gitRepo(t)
	c := startHost(t, 20*time.Millisecond)
	for _, id := range []string{"aaaa1111", "bbbb2222"} {
		c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
			"thread": "t-old", "comments": []any{comment(id, "/", "Change "+id)}})
	}
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
	done := func(id string) {
		writeFile(t, filepath.Join(folder, ".review", "outcomes", id+".json"), `{"status": "done", "reply": "Done."}`)
		if o := c.outcome(); o["id"] != id {
			t.Fatalf("outcome: %v", o)
		}
	}
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title A</h1>\n<p>Body</p>\n")
	writeFile(t, filepath.Join(folder, "style.css"), "h1 { color: green; }\n") // the other comment's
	done("aaaa1111")
	done("bbbb2222")
	r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
	if r["undone"] != false || r["asked"] != true {
		t.Fatalf("undo: %v", r)
	}
	if got := readText(t, filepath.Join(folder, "style.css")); got != "h1 { color: green; }\n" {
		t.Fatalf("the other comment's change must stay: %q", got)
	}
	if got := readText(t, filepath.Join(folder, "index.html")); got != "<h1>Title A</h1>\n<p>Body</p>\n" {
		t.Fatalf("nothing changes until the agent does it: %q", got)
	}
	if !strings.Contains(readText(t, filepath.Join(fake, "stdin-send")), "another comment") {
		t.Fatal("the agent is told why")
	}
}

// An undo made by the host while another comment is being worked on lands in
// that comment's snapshots: undoing it would bring the first change back.
func TestUndoAfterAnUndoInItsWindowAsksTheAgent(t *testing.T) {
	setup(t)
	_, folder := gitRepo(t)
	c := startHost(t, 20*time.Millisecond)
	sendAndWork(t, c, folder, "aaaa1111", func() {
		writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title A</h1>\n<p>Body</p>\n")
	})
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": "t-old", "comments": []any{comment("bbbb2222", "/", "Green")}})
	if r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"}); r["undone"] != true {
		t.Fatalf("undo A: %v", r)
	}
	writeFile(t, filepath.Join(folder, "style.css"), "h1 { color: green; }\n")
	writeFile(t, filepath.Join(folder, ".review", "outcomes", "bbbb2222.json"), `{"status": "done", "reply": "Green."}`)
	for o := c.outcome(); o["id"] != "bbbb2222"; o = c.outcome() {
	}
	r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "bbbb2222"})
	if r["undone"] != false || r["asked"] != true {
		t.Fatalf("undo B: %v", r)
	}
	if got := readText(t, filepath.Join(folder, "index.html")); got != "<h1>Old title</h1>\n<p>Body</p>\n" {
		t.Fatalf("A stays undone: %q", got)
	}
}

// One after the other, each change is undone by the host, in any order.
func TestUndoOneAfterTheOther(t *testing.T) {
	setup(t)
	_, folder := gitRepo(t)
	c := startHost(t, 20*time.Millisecond)
	sendAndWork(t, c, folder, "aaaa1111", func() {
		writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title A</h1>\n<p>Body</p>\n")
	})
	sendAndWork(t, c, folder, "bbbb2222", func() {
		writeFile(t, filepath.Join(folder, "style.css"), "h1 { color: green; }\n")
	})
	for _, id := range []string{"aaaa1111", "bbbb2222"} {
		if r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": id}); r["undone"] != true {
			t.Fatalf("undo %s: %v", id, r)
		}
	}
	if got := readText(t, filepath.Join(folder, "index.html")); got != "<h1>Old title</h1>\n<p>Body</p>\n" {
		t.Fatalf("index.html: %q", got)
	}
	if got := readText(t, filepath.Join(folder, "style.css")); got != "h1 { color: blue; }\n" {
		t.Fatalf("style.css: %q", got)
	}
}

// Requests and the watch loop snapshot the same folder at once: the private
// repository is used by one of them at a time.
func TestSnapshotsAtOnce(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	siteFiles(t, folder)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok, err := snapshot(folder); err != nil || !ok {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("snapshot: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(shadowDir(folder), "info", "*.tmp*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
