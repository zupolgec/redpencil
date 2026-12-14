package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const t3Timeout = 60 * time.Second

// findT3 returns the t3 binary: REDPENCIL_T3, then ~/.t3/bin/t3, then PATH.
func findT3() string {
	if p := os.Getenv("REDPENCIL_T3"); p != "" {
		if p, ok := executable(p); ok {
			return p
		}
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil {
		if p, ok := executable(filepath.Join(home, ".t3", "bin", "t3")); ok {
			return p
		}
	}
	if p, err := exec.LookPath("t3"); err == nil {
		return p
	}
	return ""
}

// runT3 runs t3 with args and stdin; it returns stdout, or an error with stderr.
func runT3(bin string, stdin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), t3Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return out.Bytes(), fmt.Errorf("t3 %s: %w: %s", strings.Join(args[:2], " "), err,
			strings.TrimSpace(errOut.String()))
	}
	return out.Bytes(), nil
}

// Thread is a T3 thread as the extension lists it.
type Thread struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Link   string `json:"link,omitempty"`
}

func listThreads(bin, folder string) ([]Thread, error) {
	out, err := runT3(bin, "", "thread", "list", "--project", folder, "--json")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ThreadID string `json:"threadId"`
		ID       string `json:"id"`
		Title    string `json:"title"`
		Status   string `json:"status"`
		Link     string `json:"link"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("t3 thread list output: %w", err)
	}
	threads := make([]Thread, 0, len(raw))
	for _, r := range raw {
		id := r.ThreadID
		if id == "" {
			id = r.ID
		}
		threads = append(threads, Thread{ID: id, Title: r.Title, Status: r.Status, Link: r.Link})
	}
	return threads, nil
}

// startThread starts a thread in the project of folder with message on stdin.
func startThread(bin, folder, title, message string) (Thread, error) {
	out, err := runT3(bin, message, "thread", "start", "--json", "--title", title, folder, "-")
	if err != nil {
		return Thread{}, err
	}
	t := parseStarted(out)
	if !validThread(t.ID) {
		return Thread{}, fmt.Errorf("no thread id in t3 output %q", out)
	}
	return t, nil
}

// Thread ids go to t3 as arguments: T3 Code's are UUIDs, the tests use short
// names like t-old. Letters, digits, - and _, never a leading -: an id never
// reads as an option.
var threadPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_:-]{0,127}$`)

func validThread(id string) bool { return threadPattern.MatchString(id) }

func sendToThread(bin, thread, message string) error {
	if !validThread(thread) {
		return fmt.Errorf("t3 thread send: %q is not a thread id", thread)
	}
	_, err := runT3(bin, message, "thread", "send", thread, "-")
	return err
}

// parseStarted reads the thread id printed by `t3 thread start`: JSON with
// threadId or id (maybe inside "thread"), a JSON string, or a bare id line.
func parseStarted(out []byte) Thread {
	text := strings.TrimSpace(string(out))
	var obj struct {
		ThreadID string `json:"threadId"`
		ID       string `json:"id"`
		Link     string `json:"link"`
		Thread   *struct {
			ThreadID string `json:"threadId"`
			ID       string `json:"id"`
			Link     string `json:"link"`
		} `json:"thread"`
	}
	if json.Unmarshal([]byte(text), &obj) == nil {
		t := Thread{ID: firstOf(obj.ThreadID, obj.ID), Link: obj.Link}
		if obj.Thread != nil && t.ID == "" {
			t = Thread{ID: firstOf(obj.Thread.ThreadID, obj.Thread.ID), Link: obj.Thread.Link}
		}
		return t
	}
	var s string
	if json.Unmarshal([]byte(text), &s) == nil {
		return Thread{ID: s}
	}
	for _, line := range strings.Split(text, "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			return Thread{ID: f[len(f)-1]}
		}
	}
	return Thread{}
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// threadLink finds the link of a thread in the project's list, if any.
func threadLink(bin, folder, id string) string {
	threads, err := listThreads(bin, folder)
	if err != nil {
		return ""
	}
	for _, t := range threads {
		if t.ID == id {
			return t.Link
		}
	}
	return ""
}
