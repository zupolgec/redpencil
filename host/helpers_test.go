package main

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeT3 records each call in $FAKE_T3_DIR: argv-<subcommand> and
// stdin-<subcommand>. "list" prints list.json from there (or fails without it),
// "start" prints {"threadId": "t-new"}.
const fakeT3 = `#!/bin/sh
dir="$FAKE_T3_DIR"
printf '%s\n' "$@" > "$dir/argv-$2"
cat > "$dir/stdin-$2"
case "$2" in
  start) echo '{"threadId":"t-new"}' ;;
  list)
    if [ -f "$dir/list.json" ]; then cat "$dir/list.json"
    else echo "No T3 Code project matches '$4'." >&2; exit 1; fi ;;
esac
`

// setup gives each test its own HOME and a fake t3; it returns the fake's folder.
func setup(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("T3CODE_HOME", "") // T3 Code's own state: under the test's HOME, never the real one
	dir := t.TempDir()
	bin := filepath.Join(dir, "t3")
	if err := os.WriteFile(bin, []byte(fakeT3), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REDPENCIL_T3", bin)
	t.Setenv("FAKE_T3_DIR", dir)
	return dir
}

// client talks to a host over pipes, like the extension does.
type client struct {
	t        *testing.T
	in       *io.PipeWriter
	messages chan map[string]any
	pushes   []map[string]any
	nextID   int
}

func startHost(t *testing.T, every time.Duration) *client {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h := newHost(outW, log.New(io.Discard, "", 0))
	h.every = every
	done := make(chan struct{})
	go func() {
		h.serve(inR)
		outW.Close()
		close(done)
	}()
	c := &client{t: t, in: inW, messages: make(chan map[string]any, 100)}
	go readAll(outR, c.messages)
	t.Cleanup(func() {
		inW.Close()
		<-done
	})
	return c
}

func readAll(r io.Reader, ch chan<- map[string]any) {
	defer close(ch)
	for {
		body, err := readMessage(r)
		if err != nil {
			return
		}
		var m map[string]any
		if json.Unmarshal(body, &m) == nil {
			ch <- m
		}
	}
}

// call sends a request and waits for its reply, keeping pushes aside.
func (c *client) call(req map[string]any) map[string]any {
	c.t.Helper()
	c.nextID++
	req["id"] = c.nextID
	if err := writeMessage(c.in, req); err != nil {
		c.t.Fatal(err)
	}
	return c.wait(func(m map[string]any) bool { return m["re"] == float64(c.nextID) })
}

func (c *client) ok(req map[string]any) map[string]any {
	c.t.Helper()
	r := c.call(req)
	if r["ok"] != true {
		c.t.Fatalf("%v failed: %v", req["type"], r["error"])
	}
	return r
}

func (c *client) fail(req map[string]any) string {
	c.t.Helper()
	r := c.call(req)
	if r["ok"] != false {
		c.t.Fatalf("%v should fail, got %v", req["type"], r)
	}
	msg, _ := r["error"].(string)
	if msg == "" || strings.Contains(msg, "\n") {
		c.t.Fatalf("error should be one short sentence, got %q", msg)
	}
	return msg
}

func (c *client) wait(match func(map[string]any) bool) map[string]any {
	c.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case m, open := <-c.messages:
			if !open {
				c.t.Fatal("host closed the connection")
			}
			if match(m) {
				return m
			}
			c.pushes = append(c.pushes, m)
		case <-timeout:
			c.t.Fatal("no answer from the host")
		}
	}
}

func (c *client) outcome() map[string]any {
	c.t.Helper()
	return c.wait(func(m map[string]any) bool { return m["type"] == "outcome" })
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
