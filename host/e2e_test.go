package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const origin = "chrome-extension://elhlpljlbcgghgoenabahnlpkmbiijlj/"

var builtBinary string

// TestMain builds the real binary once, before any test changes HOME.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "redpencil-test")
	if err != nil {
		panic(err)
	}
	builtBinary = filepath.Join(dir, "redpencil")
	if out, err := exec.Command("go", "build", "-o", builtBinary, ".").CombinedOutput(); err != nil {
		os.Stderr.Write(out)
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// TestBinaryAsChromeStartsIt runs the real binary the way Chrome does and
// talks the protocol over its stdin and stdout.
func TestBinaryAsChromeStartsIt(t *testing.T) {
	fake := setup(t)
	bin := builtBinary
	folder := t.TempDir()
	writeFile(t, filepath.Join(fake, "list.json"), `[{"threadId":"t-new","link":"https://app.t3.codes/threads/e/t-new"}]`)

	cmd := exec.Command(bin, origin)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	messages := make(chan map[string]any, 10)
	go readAll(stdout, messages)
	c := &client{t: t, in: nil, messages: messages}
	send := func(req map[string]any) map[string]any {
		c.nextID++
		req["id"] = c.nextID
		if err := writeMessage(stdin, req); err != nil {
			t.Fatal(err)
		}
		return c.wait(func(m map[string]any) bool { return m["re"] == float64(c.nextID) })
	}

	if r := send(map[string]any{"type": "hello"}); r["ok"] != true || r["version"] != version || r["t3"] != true {
		t.Fatalf("hello: %v", r)
	}
	r := send(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": nil, "comments": []any{comment("k3x9q2mw", "/", "Più spazio sotto il titolo")}})
	if r["ok"] != true || r["thread"].(map[string]any)["id"] != "t-new" {
		t.Fatalf("send: %v", r)
	}
	if !strings.Contains(readText(t, filepath.Join(fake, "stdin-start")), "Più spazio sotto il titolo") {
		t.Fatal("the message must reach t3 on stdin")
	}
	if r := send(map[string]any{"type": "watch", "folders": []any{folder}}); r["ok"] != true {
		t.Fatalf("watch: %v", r)
	}
	writeFile(t, filepath.Join(folder, ".review", "outcomes", "k3x9q2mw.json"),
		`{"status": "done", "reply": "Ho aggiunto spazio."}`)
	o := c.outcome()
	if o["id"] != "k3x9q2mw" || o["status"] != "done" || o["folder"] != folder {
		t.Fatalf("outcome: %v", o)
	}

	stdin.Close() // Chrome closes the port: the host must exit cleanly
	done := make(chan error)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v\n%s", err, stderr.String())
		}
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		t.Fatal("the host did not stop when its input closed")
	}
	if !strings.Contains(stderr.String(), "started "+version) {
		t.Fatalf("logs go to stderr, got %q", stderr.String())
	}
	if !strings.Contains(readText(t, logPath()), "sent 1 comments") {
		t.Fatal("logs go to the log file too")
	}
}

func TestInstall(t *testing.T) {
	setup(t)
	bin := builtBinary
	dir := filepath.Join(t.TempDir(), "NativeMessagingHosts")
	extra := "abcdefghijklmnopabcdefghijklmnop"
	out, err := exec.Command(bin, "install", "--extension-id", extra, "--dir", dir).CombinedOutput()
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	var m manifest
	readJSON(t, filepath.Join(dir, "dev.redpencil.host.json"), &m)
	want := manifest{
		Name: "dev.redpencil.host", Path: bin, Type: "stdio",
		AllowedOrigins: []string{origin, "chrome-extension://" + extra + "/"},
	}
	real, _ := filepath.EvalSymlinks(bin)
	if m.Name != want.Name || m.Path != real || m.Type != want.Type || !filepath.IsAbs(m.Path) ||
		strings.Join(m.AllowedOrigins, " ") != strings.Join(want.AllowedOrigins, " ") {
		got, _ := json.Marshal(m)
		t.Fatalf("manifest: %s", got)
	}

	if out, err := exec.Command(bin, "install", "--extension-id", "nope", "--dir", dir).CombinedOutput(); err == nil {
		t.Fatalf("a bad extension id must be refused: %s", out)
	}

	if out, err := exec.Command(bin, "uninstall", "--dir", dir).CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "dev.redpencil.host.json")); !os.IsNotExist(err) {
		t.Fatal("uninstall must remove the manifest")
	}
}

func TestInstallFindsBrowsers(t *testing.T) {
	setup(t)
	home := os.Getenv("HOME")
	chrome := filepath.Join(home, ".config", "google-chrome")
	if runtime.GOOS == "darwin" {
		chrome = filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
	}
	if err := os.MkdirAll(chrome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := install(nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(chrome, "NativeMessagingHosts", "dev.redpencil.host.json")
	if _, err := os.Stat(p); err != nil {
		t.Fatal("the manifest goes in the folder of the browser that is there")
	}
	if dirs := manifestDirs(); len(dirs) != 1 {
		t.Fatalf("only browsers present: %v", dirs)
	}
	if err := uninstall(nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("uninstall removes it")
	}
}
