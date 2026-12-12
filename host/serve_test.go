package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// setupServe is setup plus a private config folder (the registry) and the
// built binary as the program `open` starts in the background.
func setupServe(t *testing.T) {
	t.Helper()
	setup(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	t.Setenv("T3CODE_THREAD_ID", "")
	old := selfPath
	selfPath = func() (string, error) { return builtBinary, nil }
	t.Cleanup(func() { selfPath = old })
}

// site makes a folder to review; it returns its resolved path.
func reviewFolder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "report.html"), "<h1>Report</h1>")
	writeFile(t, filepath.Join(dir, "index.html"), "<h1>Index</h1>")
	writeFile(t, filepath.Join(dir, "css", "style.css"), "h1{}")
	writeFile(t, filepath.Join(dir, "docs", "index.html"), "<h1>Docs</h1>")
	writeFile(t, filepath.Join(dir, "empty", "note.txt"), "x")
	writeFile(t, filepath.Join(dir, ".review", "comments.json"), "[]")
	writeFile(t, filepath.Join(dir, ".git", "config"), "secret")
	writeFile(t, filepath.Join(dir, "sub", ".env"), "KEY=1")
	return dir
}

// serveInProcess runs serveReview on a free port; stop ends it and waits.
func serveInProcess(t *testing.T, folder, page string, thread *string, idle time.Duration) (origin string, done chan error, stop func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done = make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		done <- serveReview(ctx, ln, reviewConfig{folder: folder, page: page, thread: thread, idle: idle,
			log: log.New(io.Discard, "", 0)})
		close(finished)
	}()
	origin = localOrigin(ln.Addr().(*net.TCPAddr).Port)
	for i := 0; i < 100; i++ {
		if _, ok := probe(origin); ok {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopped := false
	stop = func() {
		if !stopped {
			stopped = true
			cancel()
			<-finished
		}
	}
	t.Cleanup(stop)
	return origin, done, stop
}

// get fetches url with the given Host header ("" keeps the URL's), without
// following redirects.
func get(t *testing.T, url, hostHeader string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if hostHeader != "" {
		req.Host = hostHeader
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), resp.Header
}

func TestPortIsStable(t *testing.T) {
	// computed with the old Python server's formula, so addresses don't change:
	// 4400 + int(hashlib.sha1(path.encode()).hexdigest(), 16) % 1500
	for path, want := range map[string]int{
		"/Users/x/report.html":       5546,
		"/private/tmp/a":             5809,
		"/home/u/site":               5300,
		"/Users/x/Città/report.html": 4875,
		"/p/474":                     5063, // 5061 is refused by browsers: shifted by 2
	} {
		if got := portFor(path); got != want {
			t.Errorf("portFor(%q) = %d, want %d", path, got, want)
		}
	}
}

func TestServeHostCheck(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	o, _, _ := serveInProcess(t, dir, "/report.html", nil, time.Minute)
	port := strings.TrimPrefix(o, "http://127.0.0.1:")
	if code, _, _ := get(t, o+"/report.html", "evil.test:"+port); code != 403 {
		t.Fatalf("another Host (DNS rebinding) must be refused, got %d", code)
	}
	if code, _, _ := get(t, o+"/report.html", "127.0.0.1:1"); code != 403 {
		t.Fatalf("another port in Host must be refused, got %d", code)
	}
	if code, body, _ := get(t, o+"/report.html", "localhost:"+port); code != 200 || body != "<h1>Report</h1>" {
		t.Fatalf("localhost must work: %d %q", code, body)
	}
}

func TestServeRefusesHiddenFilesAndLinksOut(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	writeFile(t, outside, "secret")
	if err := os.Symlink(outside, filepath.Join(dir, "out.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(dir, "outdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, ".git", "config"), filepath.Join(dir, "cfg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "report.html"), filepath.Join(dir, "same.html")); err != nil {
		t.Fatal(err)
	}
	o, _, _ := serveInProcess(t, dir, "/", nil, time.Minute)
	for _, p := range []string{"/.review/comments.json", "/%2ereview/comments.json", "/.git/config", "/sub/.env",
		"/out.txt", "/outdir/secret.txt", "/cfg", "/../" + filepath.Base(filepath.Dir(outside)) + "/secret.txt",
		"/empty/", "/missing.html"} {
		if code, body, _ := get(t, o+p, ""); code != 404 || strings.Contains(body, "secret") {
			t.Errorf("%s: want 404, got %d %q", p, code, body)
		}
	}
	if code, body, _ := get(t, o+"/same.html", ""); code != 200 || body != "<h1>Report</h1>" {
		t.Errorf("a link inside the folder works: %d %q", code, body)
	}
	if code, _, h := get(t, o+"/docs", ""); code != 301 || h.Get("Location") != "/docs/" {
		t.Errorf("a folder without the slash: %d %v", code, h.Get("Location"))
	}
	if code, body, _ := get(t, o+"/docs/", ""); code != 200 || body != "<h1>Docs</h1>" {
		t.Errorf("a folder serves its index.html: %d %q", code, body)
	}
	if code, body, _ := get(t, o+"/", ""); code != 200 || body != "<h1>Index</h1>" {
		t.Errorf("a folder review shows index.html at /: %d %q", code, body)
	}
}

func TestServeFileRedirectsAndNeverCaches(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	o, _, _ := serveInProcess(t, dir, "/report.html", nil, time.Minute)
	code, _, h := get(t, o+"/", "")
	if code != 302 || h.Get("Location") != "/report.html" {
		t.Fatalf("/ must go to the page: %d %q", code, h.Get("Location"))
	}
	code, _, h = get(t, o+"/css/style.css", "")
	if code != 200 || h.Get("Cache-Control") != "no-store" || !strings.HasPrefix(h.Get("Content-Type"), "text/css") {
		t.Fatalf("css: %d %v", code, h)
	}
	writeFile(t, filepath.Join(dir, "report.html"), "<h1>Edited</h1>")
	if _, body, _ := get(t, o+"/report.html", ""); body != "<h1>Edited</h1>" {
		t.Fatalf("the agent's edit must show at once, got %q", body)
	}
	req, _ := http.NewRequest("POST", o+"/report.html", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 405 {
		t.Fatalf("POST: %d", resp.StatusCode)
	}
}

func TestServeRegistersAndStopsWhenIdle(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	thread := "t-1"
	o, done, _ := serveInProcess(t, dir, "/report.html", &thread, 600*time.Millisecond)
	e, ok := lookupServed(o)
	if !ok || e.Folder != dir || *e.Thread != "t-1" || e.Page != "/report.html" || e.PID != os.Getpid() || e.Started == "" {
		t.Fatalf("registry entry: %+v %v", e, ok)
	}
	if !strings.Contains(readText(t, registryPath()), `"origin": "`+o+`"`) {
		t.Fatal("served.json must list the origin")
	}
	for i := 0; i < 4; i++ { // requests keep it alive
		time.Sleep(300 * time.Millisecond)
		get(t, o+"/report.html", "")
	}
	select {
	case <-done:
		t.Fatal("stopped while in use")
	default:
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop when idle")
	}
	if _, ok := lookupServed(o); ok {
		t.Fatal("the entry must go when the server stops")
	}
	if _, ok := probe(o); ok {
		t.Fatal("still answering")
	}
}

var openRe = regexp.MustCompile(`^Review open at (http://127\.0\.0\.1:(\d+))(/\S*)\n$`)

func TestOpenReusesTheServerAndRecordsTheThread(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	port := freePort(t)
	t.Setenv("T3CODE_THREAD_ID", "t-env")
	var out bytes.Buffer
	if err := openReview([]string{filepath.Join(dir, "report.html"), "--no-browser", "--port", strconv.Itoa(port)}, &out); err != nil {
		t.Fatal(err)
	}
	o := localOrigin(port)
	t.Cleanup(func() { closeReview([]string{dir}, io.Discard) })
	if out.String() != "Review open at "+o+"/report.html\n" {
		t.Fatalf("output: %q", out.String())
	}
	e, ok := lookupServed(o)
	if !ok || e.Thread == nil || *e.Thread != "t-env" || e.Folder != dir || e.Page != "/report.html" {
		t.Fatalf("thread from T3CODE_THREAD_ID: %+v", e)
	}
	first := e.PID

	out.Reset()
	if err := openReview([]string{"--thread", "t-two", "--no-browser", "--port", strconv.Itoa(port), filepath.Join(dir, "report.html")}, &out); err != nil {
		t.Fatal(err)
	}
	e, _ = lookupServed(o)
	if e.PID != first || *e.Thread != "t-two" || out.String() != "Review open at "+o+"/report.html\n" {
		t.Fatalf("the running server must be reused with the new thread: %+v %q", e, out.String())
	}

	out.Reset()
	if err := closeReview([]string{filepath.Join(dir, "report.html")}, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Review closed: "+o+"\n" {
		t.Fatalf("close: %q", out.String())
	}
	if _, ok := lookupServed(o); ok {
		t.Fatal("close must remove the entry")
	}
	if _, ok := probe(o); ok {
		t.Fatal("close must stop the server")
	}
	out.Reset()
	closeReview([]string{dir}, &out)
	if !strings.HasPrefix(out.String(), "No review open for ") {
		t.Fatalf("close again: %q", out.String())
	}
}

func TestOpenWithoutThread(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	port := freePort(t)
	if err := openReview([]string{dir, "--no-browser", "--port", strconv.Itoa(port)}, io.Discard); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeReview([]string{dir}, io.Discard) })
	e, ok := lookupServed(localOrigin(port))
	if !ok || e.Thread != nil || e.Page != "/" {
		t.Fatalf("no thread: %+v", e)
	}
}

func TestOpenRefusesBadTargets(t *testing.T) {
	setupServe(t)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.html"), "x")
	for _, args := range [][]string{{filepath.Join(dir, "missing.html")}, {dir}, {}, {dir, dir}} {
		if err := openReview(append(args, "--no-browser"), io.Discard); err == nil {
			t.Errorf("open %v must fail", args)
		}
	}
}

func TestSiteSuggestHello(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	thread := "t-9"
	o, _, stop := serveInProcess(t, dir, "/report.html", &thread, time.Minute)
	// a server that died without saying so
	dead := localOrigin(freePort(t))
	if err := register(served{Origin: dead, Folder: "/gone", PID: 1}); err != nil {
		t.Fatal(err)
	}
	c := startHost(t, time.Second)

	r := c.ok(map[string]any{"type": "site", "origin": o})
	if r["folder"] != dir || r["thread"] != "t-9" || r["page"] != "/report.html" {
		t.Fatalf("site: %v", r)
	}
	localhost := strings.Replace(o, "127.0.0.1", "localhost", 1)
	if r := c.ok(map[string]any{"type": "site", "origin": localhost}); r["folder"] != dir {
		t.Fatalf("site via localhost: %v", r)
	}
	r = c.ok(map[string]any{"type": "site", "origin": "https://sito.test"})
	if _, has := r["folder"]; !has || r["folder"] != nil {
		t.Fatalf("unknown origin: %v", r)
	}

	home := os.Getenv("HOME")
	os.MkdirAll(filepath.Join(home, "Herd", "sito"), 0o755)
	r = c.ok(map[string]any{"type": "suggest", "origin": o})
	if f := r["folders"].([]any); len(f) != 1 || f[0] != dir {
		t.Fatalf("suggest for a review server: %v", r["folders"])
	}
	r = c.ok(map[string]any{"type": "suggest", "origin": "https://sito.test"})
	if f := r["folders"].([]any); len(f) != 1 || f[0] != filepath.Join(home, "Herd", "sito") {
		t.Fatalf("suggest for a site is unchanged: %v", r["folders"])
	}

	r = c.ok(map[string]any{"type": "hello"})
	if s := r["served"].([]any); len(s) != 1 || s[0] != o {
		t.Fatalf("hello served: %v", r["served"])
	}
	if _, ok := lookupServed(dead); ok {
		t.Fatal("hello must drop the dead server from the registry")
	}
	stop()
	r = c.ok(map[string]any{"type": "hello"})
	if s := r["served"].([]any); len(s) != 0 {
		t.Fatalf("hello after stop: %v", r["served"])
	}
}

// TestOpenAndCloseWithTheBinary runs `redpencil open` and `close` for real,
// at the page's own port.
func TestOpenAndCloseWithTheBinary(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	page := filepath.Join(dir, "report.html")
	cmd := exec.Command(builtBinary, "open", page, "--no-browser", "--idle", "60")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("open: %v %s", err, out)
	}
	t.Cleanup(func() { exec.Command(builtBinary, "close", dir).Run() })
	m := openRe.FindStringSubmatch(string(out))
	if m == nil || m[3] != "/report.html" {
		t.Fatalf("open printed %q", out)
	}
	port, _ := strconv.Atoi(m[2])
	if want := portFor(page); port < want || port > want+11 {
		t.Fatalf("port %d, want %d (or the next free one)", port, want)
	}
	if code, body, _ := get(t, m[1]+"/", ""); code != 302 {
		t.Fatalf("/: %d %q", code, body)
	}
	if code, body, _ := get(t, m[1]+"/report.html", ""); code != 200 || body != "<h1>Report</h1>" {
		t.Fatalf("page: %d %q", code, body)
	}
	if !strings.Contains(readText(t, filepath.Join(filepath.Dir(logPath()), "serve.log")), "serving "+dir) {
		t.Fatal("the server logs next to the host's log")
	}
	again, err := exec.Command(builtBinary, "open", page, "--no-browser").Output()
	if err != nil || string(again) != string(out) {
		t.Fatalf("open again: %v %q", err, again)
	}
	closed, err := exec.Command(builtBinary, "close", page).Output()
	if err != nil || string(closed) != "Review closed: "+m[1]+"\n" {
		t.Fatalf("close: %v %q", err, closed)
	}
	if _, ok := probe(m[1]); ok {
		t.Fatal("still running after close")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestOpenRecordsThePrompt(t *testing.T) {
	setupServe(t)
	dir := reviewFolder(t)
	port := freePort(t)
	writeFile(t, filepath.Join(dir, "..", "prompt-one.md"), "uno")
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	if err := openReview([]string{"report.html", "--no-browser", "--port", strconv.Itoa(port), "--prompt", "../prompt-one.md"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeReview([]string{dir}, io.Discard) })
	e, ok := lookupServed(localOrigin(port))
	if want := filepath.Join(filepath.Dir(dir), "prompt-one.md"); !ok || e.Prompt != want {
		t.Fatalf("prompt must be stored as an absolute path %q: %+v", want, e)
	}

	// reopening without --prompt keeps it, with another one replaces it
	if err := openReview([]string{dir, "--no-browser", "--port", strconv.Itoa(port)}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if e, _ = lookupServed(localOrigin(port)); e.Prompt == "" {
		t.Fatalf("reopen without --prompt keeps it: %+v", e)
	}
	writeFile(t, filepath.Join(dir, "..", "prompt-two.md"), "due")
	if err := openReview([]string{dir, "--no-browser", "--port", strconv.Itoa(port), "--prompt", filepath.Join(dir, "..", "prompt-two.md")}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if e, _ = lookupServed(localOrigin(port)); filepath.Base(e.Prompt) != "prompt-two.md" {
		t.Fatalf("reopen with --prompt replaces it: %+v", e)
	}

	if err := openReview([]string{dir, "--no-browser", "--prompt", "missing.md"}, io.Discard); err == nil {
		t.Fatal("a missing prompt file must be refused")
	}
}
