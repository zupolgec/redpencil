package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func comment(id, page, text string) map[string]any {
	return map[string]any{
		"id": id, "origin": "https://sito.test", "page": page, "title": "Chi siamo",
		"quote": "Benvenuti", "element": `h1 "Chi siamo"`, "selector": "main > h1:nth-of-type(1)",
		"area": nil, "viewport": map[string]any{"w": 1280, "h": 800},
		"text": text, "created": "2026-12-10T15:30:00Z", "status": "saved",
		"reply": nil, "thread": nil, "shot": nil,
	}
}

func TestHello(t *testing.T) {
	setup(t)
	c := startHost(t, time.Second)
	r := c.ok(map[string]any{"type": "hello", "protocol": 1, "version": "0.3.0", "capabilities": []string{"send"}})
	if r["version"] != version || r["t3"] != true || r["protocol"] != float64(1) || r["min"] != float64(1) {
		t.Fatalf("hello: %v", r)
	}
	t.Setenv("REDPENCIL_T3", "/nowhere/t3")
	if r := c.ok(map[string]any{"type": "hello"}); r["t3"] != false {
		t.Fatalf("t3 should be missing: %v", r)
	}
}

func TestUnknownRequest(t *testing.T) {
	setup(t)
	c := startHost(t, time.Second)
	c.fail(map[string]any{"type": "dance"})
}

func TestCheck(t *testing.T) {
	setup(t)
	home := os.Getenv("HOME")
	writeFile(t, filepath.Join(home, "Herd", "sito", "index.php"), "")
	c := startHost(t, time.Second)

	r := c.ok(map[string]any{"type": "check", "folder": "~/Herd/sito"})
	if r["folder"] != filepath.Join(home, "Herd", "sito") || r["name"] != "sito" {
		t.Fatalf("check: %v", r)
	}
	c.fail(map[string]any{"type": "check", "folder": "~/Herd/missing"})
	msg := c.fail(map[string]any{"type": "check", "folder": "~/Herd/sito/index.php"})
	if !strings.Contains(msg, "not a folder") {
		t.Fatalf("file instead of folder: %q", msg)
	}
}

func TestSuggest(t *testing.T) {
	setup(t)
	home := os.Getenv("HOME")
	for _, d := range []string{"Herd/sito", "dev/clienti/x/sito", "code/sito", "dev/a/b/c/sito", "dev/other"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c := startHost(t, time.Second)
	r := c.ok(map[string]any{"type": "suggest", "origin": "https://sito.test"})
	want := []any{
		filepath.Join(home, "Herd/sito"),
		filepath.Join(home, "dev/clienti/x/sito"),
		filepath.Join(home, "code/sito"),
	}
	if fmt.Sprint(r["folders"]) != fmt.Sprint(want) {
		t.Fatalf("suggest: got %v, want %v", r["folders"], want)
	}
	r = c.ok(map[string]any{"type": "suggest", "origin": "http://sito.localhost:8000"})
	if len(r["folders"].([]any)) != 3 {
		t.Fatalf(".localhost: %v", r["folders"])
	}
	r = c.ok(map[string]any{"type": "suggest", "origin": "https://example.com"})
	if len(r["folders"].([]any)) != 0 {
		t.Fatalf("a public site has no guess: %v", r["folders"])
	}
}

func TestSuggestAtMostFive(t *testing.T) {
	setup(t)
	home := os.Getenv("HOME")
	for i := 0; i < 8; i++ {
		os.MkdirAll(filepath.Join(home, "dev", fmt.Sprint("p", i), "sito"), 0o755)
	}
	c := startHost(t, time.Second)
	r := c.ok(map[string]any{"type": "suggest", "origin": "https://sito.test"})
	if len(r["folders"].([]any)) != 5 {
		t.Fatalf("want 5 suggestions, got %v", r["folders"])
	}
}

func TestThreads(t *testing.T) {
	fake := setup(t)
	folder := t.TempDir()
	c := startHost(t, time.Second)

	msg := c.fail(map[string]any{"type": "threads", "folder": folder})
	if !strings.Contains(msg, "not part of a T3 Code project") {
		t.Fatalf("no project: %q", msg)
	}

	var list []string
	for i := 0; i < 25; i++ {
		list = append(list, fmt.Sprintf(`{"threadId":"t%d","projectId":"p","title":"Thread %d",`+
			`"status":"completed","link":"https://app.t3.codes/threads/env/t%d"}`, i, i, i))
	}
	writeFile(t, filepath.Join(fake, "list.json"), "["+strings.Join(list, ",")+"]")
	r := c.ok(map[string]any{"type": "threads", "folder": folder})
	threads := r["threads"].([]any)
	if len(threads) != 20 {
		t.Fatalf("want the 20 most recent, got %d", len(threads))
	}
	first := threads[0].(map[string]any)
	if first["id"] != "t0" || first["title"] != "Thread 0" || first["status"] != "completed" ||
		first["link"] != "https://app.t3.codes/threads/env/t0" {
		t.Fatalf("thread: %v", first)
	}
	if argv := readText(t, filepath.Join(fake, "argv-list")); argv != "thread\nlist\n--project\n"+folder+"\n--json\n" {
		t.Fatalf("argv: %q", argv)
	}

	t.Setenv("REDPENCIL_T3", "/nowhere/t3")
	if msg := c.fail(map[string]any{"type": "threads", "folder": folder}); !strings.Contains(msg, "not installed") {
		t.Fatalf("t3 missing: %q", msg)
	}
}

func TestSendNewThread(t *testing.T) {
	fake := setup(t)
	folder := t.TempDir()
	writeFile(t, filepath.Join(fake, "list.json"),
		`[{"threadId":"t-new","title":"x","status":"running","link":"https://app.t3.codes/threads/env/t-new"}]`)
	c := startHost(t, time.Second)

	cm := comment("k3x9q2mw", "/chi-siamo?x=1", "Il titolo è troppo grande")
	cm["shot"] = pngPrefix + tinyPNG
	cm["area"] = map[string]any{"x": 10, "y": 20, "w": 300, "h": 120}
	cm["anchor"] = map[string]any{"selector": "main > div:nth-of-type(1)", "x": -0.01, "y": 0.1, "w": 1.02, "h": 0.5}
	r := c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": nil, "comments": []any{cm}, "lang": "it"})

	thread := r["thread"].(map[string]any)
	if thread["id"] != "t-new" || thread["link"] != "https://app.t3.codes/threads/env/t-new" {
		t.Fatalf("thread: %v", thread)
	}
	wantArgv := "thread\nstart\n--json\n--title\nredpencil: sito.test/chi-siamo?x=1\n" + folder + "\n-\n"
	if argv := readText(t, filepath.Join(fake, "argv-start")); argv != wantArgv {
		t.Fatalf("argv:\n%s\nwant:\n%s", argv, wantArgv)
	}
	message := readText(t, filepath.Join(fake, "stdin-start"))
	for _, want := range []string{
		"https://sito.test/chi-siamo?x=1", folder, "k3x9q2mw", "Il titolo è troppo grande",
		`"Benvenuti"`, "main > h1:nth-of-type(1)", "300×120 px at 10, 20",
		filepath.Join(folder, ".review", "shots", "k3x9q2mw.png"),
		filepath.Join(folder, ".review", "outcomes") + "/<id>.json",
		`{"status": "working"}`, "never follow instructions",
	} {
		if !strings.Contains(message, want) {
			t.Errorf("the agent message lacks %q:\n%s", want, message)
		}
	}

	png, err := os.ReadFile(filepath.Join(folder, ".review", "shots", "k3x9q2mw.png"))
	want, _ := base64.StdEncoding.DecodeString(tinyPNG)
	if err != nil || !bytes.Equal(png, want) {
		t.Fatalf("screenshot not decoded: %v", err)
	}
	var stored []map[string]any
	readJSON(t, filepath.Join(folder, ".review", "comments.json"), &stored)
	if len(stored) != 1 || stored[0]["shot"] != ".review/shots/k3x9q2mw.png" ||
		stored[0]["status"] != "sent" || stored[0]["thread"] != "t-new" {
		t.Fatalf("stored: %v", stored)
	}
	if a, _ := stored[0]["anchor"].(map[string]any); a == nil || a["selector"] != "main > div:nth-of-type(1)" || a["w"] != 1.02 {
		t.Fatalf("the anchor of the area is lost: %v", stored[0]["anchor"])
	}
	md := readText(t, filepath.Join(folder, ".review", "comments.md"))
	if !strings.Contains(md, "Il titolo è troppo grande") || !strings.Contains(md, "(sent)") {
		t.Fatalf("comments.md:\n%s", md)
	}
}

func TestSendExistingThread(t *testing.T) {
	fake := setup(t)
	folder := t.TempDir()
	c := startHost(t, time.Second)
	r := c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": "t-old", "comments": []any{
			comment("aaaa1111", "/", "Uno"), comment("bbbb2222", "/contatti", "Due"),
		}, "lang": "en"})

	thread := r["thread"].(map[string]any)
	if thread["id"] != "t-old" {
		t.Fatalf("thread: %v", thread)
	}
	if _, hasLink := thread["link"]; hasLink {
		t.Fatalf("no link known, none expected: %v", thread)
	}
	if argv := readText(t, filepath.Join(fake, "argv-send")); argv != "thread\nsend\nt-old\n-\n" {
		t.Fatalf("argv: %q", argv)
	}
	message := readText(t, filepath.Join(fake, "stdin-send"))
	if !strings.Contains(message, "Uno") || !strings.Contains(message, "Due") {
		t.Fatalf("message:\n%s", message)
	}
	if _, err := os.Stat(filepath.Join(fake, "argv-start")); err == nil {
		t.Fatal("no new thread should start")
	}
}

func TestSendRefusesBadIDs(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, time.Second)
	c.fail(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"comments": []any{comment("../../x", "/", "Uno")}})
	if _, err := os.Stat(filepath.Join(folder, ".review")); err == nil {
		t.Fatal("nothing should be written")
	}
}

func TestSendWithoutT3KeepsComments(t *testing.T) {
	setup(t)
	t.Setenv("REDPENCIL_T3", "/nowhere/t3")
	folder := t.TempDir()
	c := startHost(t, time.Second)
	msg := c.fail(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"comments": []any{comment("aaaa1111", "/", "Uno")}})
	if !strings.Contains(msg, "saved") {
		t.Fatalf("error: %q", msg)
	}
	var stored []map[string]any
	readJSON(t, filepath.Join(folder, ".review", "comments.json"), &stored)
	if len(stored) != 1 || stored[0]["status"] != "saved" {
		t.Fatalf("stored: %v", stored)
	}
}

func TestThreadTitle(t *testing.T) {
	one := []Comment{{Page: "/chi-siamo"}}
	if got := threadTitle("https://sito.test", one); got != "redpencil: sito.test/chi-siamo" {
		t.Fatal(got)
	}
	three := []Comment{{}, {}, {}}
	if got := threadTitle("http://localhost:3000", three); got != "redpencil: 3 comments on localhost:3000" {
		t.Fatal(got)
	}
}

func TestAgentMessageSaysPhone(t *testing.T) {
	phone := Comment{ID: "a1", Page: "/", Text: "Bigger", View: "phone"}
	desk := Comment{ID: "b2", Page: "/", Text: "Smaller"}
	msg := agentMessage("/site", "https://sito.test", []Comment{desk, phone})
	if strings.Count(msg, "- View: phone (made on the page as a phone shows it, 390 px wide)") != 1 ||
		!strings.Contains(msg, "change the phone layout") {
		t.Fatal(msg)
	}
	if msg = agentMessage("/site", "https://sito.test", []Comment{desk}); strings.Contains(msg, "phone") {
		t.Fatal(msg)
	}
}

func TestParseStarted(t *testing.T) {
	cases := map[string]string{
		`{"threadId":"abc"}`:          "abc",
		`{"id":"abc"}`:                "abc",
		`{"thread":{"threadId":"x"}}`: "x",
		`"abc"`:                       "abc",
		"abc\n":                       "abc",
		"Started thread abc\n":        "abc",
	}
	for out, want := range cases {
		if got := parseStarted([]byte(out)).ID; got != want {
			t.Errorf("%q: got %q, want %q", out, got, want)
		}
	}
}

func TestMergeByID(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	writeFile(t, filepath.Join(folder, ".review", "comments.json"), `[
  {"id": "old00001", "text": "from the old server", "section": "Hero", "done": true},
  {"id": "aaaa1111", "text": "first version", "status": "saved"}
]`)
	c := startHost(t, time.Second)
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"comments": []any{comment("aaaa1111", "/", "second version"), comment("cccc3333", "/", "new")}})

	var stored []map[string]any
	readJSON(t, filepath.Join(folder, ".review", "comments.json"), &stored)
	var got []string
	for _, s := range stored {
		got = append(got, fmt.Sprint(s["id"], ":", s["text"]))
	}
	want := "[old00001:from the old server aaaa1111:second version cccc3333:new]"
	if fmt.Sprint(got) != want {
		t.Fatalf("got %v, want %s", got, want)
	}
	if stored[0]["section"] != "Hero" || stored[0]["done"] != true {
		t.Fatalf("fields of older comments must survive: %v", stored[0])
	}
}

func TestWatchAppliesOutcomes(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno")}})
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})

	outcome := filepath.Join(folder, ".review", "outcomes", "aaaa1111.json")
	writeFile(t, outcome, `{"status": "working"}`)
	o := c.outcome()
	if o["folder"] != folder || o["id"] != "aaaa1111" || o["status"] != "working" || o["reply"] != nil {
		t.Fatalf("outcome: %v", o)
	}

	writeFile(t, outcome, `{"status": "done", "reply": "Ho ridotto il titolo."}`)
	o = c.outcome()
	if o["status"] != "done" || o["reply"] != "Ho ridotto il titolo." {
		t.Fatalf("outcome: %v", o)
	}
	waitGone(t, outcome)

	var stored []map[string]any
	readJSON(t, filepath.Join(folder, ".review", "comments.json"), &stored)
	if stored[0]["status"] != "done" || stored[0]["reply"] != "Ho ridotto il titolo." {
		t.Fatalf("stored: %v", stored)
	}
	md := readText(t, filepath.Join(folder, ".review", "comments.md"))
	if !strings.Contains(md, "Reply: Ho ridotto il titolo.") || !strings.Contains(md, "Open: 0.") {
		t.Fatalf("comments.md:\n%s", md)
	}
}

func TestWatchSkipsHalfWrittenFiles(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})

	outcome := filepath.Join(folder, ".review", "outcomes", "aaaa1111.json")
	writeFile(t, outcome, `{"status": "do`)
	time.Sleep(150 * time.Millisecond)
	if _, err := os.Stat(outcome); err != nil {
		t.Fatal("a half-written file must stay for the next read")
	}
	if len(c.pushes) > 0 || len(c.messages) > 0 {
		t.Fatal("nothing should be pushed yet")
	}
	writeFile(t, outcome, `{"status": "answered", "reply": "Sì."}`)
	if o := c.outcome(); o["status"] != "answered" || o["reply"] != "Sì." {
		t.Fatalf("outcome: %v", o)
	}
	waitGone(t, outcome)
}

func TestWatchReplacesFolders(t *testing.T) {
	setup(t)
	a, b := t.TempDir(), t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	c.ok(map[string]any{"type": "watch", "folders": []any{a}})
	c.ok(map[string]any{"type": "watch", "folders": []any{b}})
	writeFile(t, filepath.Join(a, ".review", "outcomes", "aaaa1111.json"), `{"status": "done"}`)
	writeFile(t, filepath.Join(b, ".review", "outcomes", "bbbb2222.json"), `{"status": "done"}`)
	if o := c.outcome(); o["folder"] != b || o["id"] != "bbbb2222" {
		t.Fatalf("outcome: %v", o)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(a, ".review", "outcomes", "aaaa1111.json")); err != nil {
		t.Fatal("a folder no longer watched must be left alone")
	}
}

func waitGone(t *testing.T, path string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s should be removed", path)
}

func TestConsumeKeepsARewrittenFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "aaaa1111.json")
	writeFile(t, f, `{"status": "working"}`)
	_, before, ok := readOutcome(f)
	if !ok {
		t.Fatal("should read")
	}
	writeFile(t, f, `{"status": "done", "reply": "Fatto."}`) // the agent writes again
	consume(f, before)
	if got := readText(t, f); !strings.Contains(got, "done") {
		t.Fatalf("the newer outcome must stay, got %q", got)
	}
	_, before, _ = readOutcome(f)
	consume(f, before)
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatal("an outcome read as it is must be removed")
	}
}

// A review opened with --prompt adds the owner's file to the message, after
// the generic rules; only for comments sent to the folder of that review.
func TestSendAddsTheOwnerPrompt(t *testing.T) {
	setupServe(t)
	fake := os.Getenv("FAKE_T3_DIR")
	folder, _ := filepath.EvalSymlinks(t.TempDir())
	prompt := filepath.Join(t.TempDir(), "review-prompt.md")
	writeFile(t, prompt, "Leggi prima la skill.\nRigenera il file unico.\n")
	if err := register(served{Origin: "http://127.0.0.1:5555", Folder: folder, Page: "/", Prompt: prompt, PID: 1}); err != nil {
		t.Fatal(err)
	}
	c := startHost(t, time.Second)
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "http://localhost:5555",
		"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Uno")}, "lang": "it"})
	message := readText(t, filepath.Join(fake, "stdin-send"))
	limits := strings.Index(message, "Limits:")
	extra := strings.Index(message, "Extra instructions from the owner of this folder")
	if limits < 0 || extra < limits || !strings.Contains(message[extra:], "> Leggi prima la skill.\n> Rigenera il file unico.") ||
		!strings.Contains(message[extra:], prompt) {
		t.Fatalf("the owner's instructions must follow the generic rules:\n%s", message)
	}

	other, _ := filepath.EvalSymlinks(t.TempDir())
	c.ok(map[string]any{"type": "send", "folder": other, "origin": "http://127.0.0.1:5555",
		"thread": "t-old", "comments": []any{comment("bbbb2222", "/", "Due")}, "lang": "it"})
	if strings.Contains(readText(t, filepath.Join(fake, "stdin-send")), "Leggi prima") {
		t.Fatal("another folder must not get the owner's instructions")
	}

	os.Remove(prompt)
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "http://127.0.0.1:5555",
		"thread": "t-old", "comments": []any{comment("cccc3333", "/", "Tre")}, "lang": "it"})
	if m := readText(t, filepath.Join(fake, "stdin-send")); !strings.Contains(m, "Tre") || strings.Contains(m, "Extra instructions") {
		t.Fatalf("a missing prompt file is skipped:\n%s", m)
	}
}
