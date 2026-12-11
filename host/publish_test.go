package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The agent is told whether the page shows its change on reload (a site served
// from this folder) or only after a deploy, which it must not do on its own.
func TestAgentMessageLiveOrNot(t *testing.T) {
	one := []Comment{{ID: "a1", Page: "/", Text: "Bigger"}}
	for _, origin := range []string{"http://127.0.0.1:5458", "http://localhost:3000", "https://sito.test",
		"http://app.localhost:8000", "http://[::1]:8080"} {
		msg := agentMessage("/site", origin, one)
		if !strings.Contains(msg, "show when the page reloads") || strings.Contains(msg, "previews") {
			t.Errorf("%s is live from the folder:\n%s", origin, msg)
		}
	}
	msg := agentMessage("/site", "https://boxe.16bit.cloud", one)
	for _, want := range []string{
		"served from elsewhere", "Do NOT deploy",
		"/site/.review/previews/<id>.png",
		`{"status": "done", "live": false, "preview": ".review/previews/<id>.png", "reply": "<what you changed, one sentence>"}`,
		"say so in the reply",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("a remote site: the message lacks %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "show when the page reloads") {
		t.Errorf("a remote site does not show the change on reload:\n%s", msg)
	}
}

// doneNotLive sends a comment to t-old and has the agent say done with live false.
func doneNotLive(t *testing.T, c *client, folder, id, outcome string) map[string]any {
	t.Helper()
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://boxe.example.com",
		"thread": "t-old", "comments": []any{comment(id, "/", "Bigger title")}})
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
	writeFile(t, filepath.Join(folder, ".review", "outcomes", id+".json"), outcome)
	return c.outcome()
}

func TestOutcomeNotLiveWithPreview(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	png, _ := base64.StdEncoding.DecodeString(tinyPNG)
	writeFile(t, filepath.Join(folder, ".review", "previews", "aaaa1111.png"), string(png))
	o := doneNotLive(t, c, folder, "aaaa1111",
		`{"status": "done", "live": false, "preview": ".review/previews/aaaa1111.png", "reply": "Bigger now."}`)
	if o["status"] != "done" || o["live"] != false || o["reply"] != "Bigger now." {
		t.Fatalf("outcome: %v", o)
	}
	if o["preview"] != "data:image/png;base64,"+tinyPNG {
		t.Fatalf("the preview should come as a data URL: %v", o["preview"])
	}
	s := storedComment(t, folder, "aaaa1111")
	if s["live"] != false || s["preview"] != ".review/previews/aaaa1111.png" {
		t.Fatalf("stored: %v", s)
	}
	if md := readText(t, filepath.Join(folder, ".review", "comments.md")); !strings.Contains(md, "waiting to be published") {
		t.Fatalf("comments.md:\n%s", md)
	}

	// without live: as before, the change shows on the page
	writeFile(t, filepath.Join(folder, ".review", "outcomes", "aaaa1111.json"), `{"status": "done", "reply": "Ok."}`)
	if o := c.outcome(); o["live"] != true || o["preview"] != nil {
		t.Fatalf("missing live means live: %v", o)
	}
	if s := storedComment(t, folder, "aaaa1111"); s["live"] != true || s["preview"] != nil {
		t.Fatalf("stored: %v", s)
	}
}

func TestOutcomePreviewMustStayInPreviews(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.png")
	writeFile(t, outside, "secret")
	writeFile(t, filepath.Join(folder, ".review", "shots", "aaaa1111.png"), "shot")
	writeFile(t, filepath.Join(folder, ".review", "previews", "note.txt"), "text")
	writeFile(t, filepath.Join(folder, ".review", "previews", "big.png"), strings.Repeat("x", maxPreview+1))
	if err := os.Symlink(outside, filepath.Join(folder, ".review", "previews", "link.png")); err != nil {
		t.Fatal(err)
	}
	c := startHost(t, 20*time.Millisecond)
	first := true
	for _, p := range []string{
		"../../../../../../" + outside, outside, ".review/previews/../shots/aaaa1111.png",
		".review/previews/note.txt", ".review/previews/big.png", ".review/previews/link.png",
		".review/previews/missing.png",
	} {
		outcome := `{"status": "done", "live": false, "preview": "` + p + `", "reply": "x"}`
		var o map[string]any
		if first {
			o = doneNotLive(t, c, folder, "aaaa1111", outcome)
			first = false
		} else {
			writeFile(t, filepath.Join(folder, ".review", "outcomes", "aaaa1111.json"), outcome)
			o = c.outcome()
		}
		if _, has := o["preview"]; has || o["live"] != false {
			t.Errorf("%s must be refused: %v", p, o)
		}
		if s := storedComment(t, folder, "aaaa1111"); s["preview"] != nil {
			t.Errorf("%s must not be stored: %v", p, s)
		}
	}
}

func TestPublishAsksTheThreadToDeploy(t *testing.T) {
	fake := setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	doneNotLive(t, c, folder, "aaaa1111", `{"status": "done", "live": false, "reply": "Bigger now."}`)
	before := storedComment(t, folder, "aaaa1111")["before"]

	// only changes waiting to be published
	c.fail(map[string]any{"type": "publish", "folder": folder, "origin": "https://boxe.example.com",
		"thread": "t-old", "ids": []any{"zzzz9999"}})

	r := c.ok(map[string]any{"type": "publish", "folder": folder, "origin": "https://boxe.example.com",
		"thread": "t-old", "ids": []any{"aaaa1111"}})
	if th, _ := r["thread"].(map[string]any); th == nil || th["id"] != "t-old" {
		t.Fatalf("reply: %v", r)
	}
	if argv := readText(t, filepath.Join(fake, "argv-send")); argv != "thread\nsend\nt-old\n-\n" {
		t.Fatalf("argv: %q", argv)
	}
	msg := readText(t, filepath.Join(fake, "stdin-send"))
	for _, want := range []string{
		"aaaa1111", "https://boxe.example.com", "confirms", "AGENTS.md", "don't guess",
		`{"status": "answered", "reply": "<your question>"}`, `{"status": "working"}`,
		`{"status": "done", "live": true, "reply": "<one sentence>"}`,
		filepath.Join(folder, ".review", "outcomes") + "/<id>.json", "Bigger title", "Bigger now.",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("the publish message lacks %q:\n%s", want, msg)
		}
	}
	s := storedComment(t, folder, "aaaa1111")
	if s["status"] != "working" || s["publishing"] != true {
		t.Fatalf("stored while publishing: %v", s)
	}

	outcome := filepath.Join(folder, ".review", "outcomes", "aaaa1111.json")
	writeFile(t, outcome, `{"status": "working"}`)
	c.outcome()
	writeFile(t, outcome, `{"status": "done", "live": true, "reply": "Published."}`)
	if o := c.outcome(); o["live"] != true || o["status"] != "done" {
		t.Fatalf("outcome: %v", o)
	}
	s = storedComment(t, folder, "aaaa1111")
	if s["live"] != true || s["publishing"] != nil || s["status"] != "done" {
		t.Fatalf("stored after publishing: %v", s)
	}
	if s["before"] != before {
		t.Fatalf("publishing must keep the snapshot of the change: %v, was %v", s["before"], before)
	}
	if md := readText(t, filepath.Join(folder, ".review", "comments.md")); strings.Contains(md, "waiting to be published") {
		t.Fatalf("comments.md:\n%s", md)
	}
}
