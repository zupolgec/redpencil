package main

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const defaultIdle = 900 // seconds without requests before a review server stops

// selfPath is the binary that `open` starts in the background (tests point
// it at the built binary).
var selfPath = os.Executable

// portFor is the port of a review: 4400 + sha1(path) % 1500 (the formula of
// the old Python server, kept), so the same page keeps the same address (and
// its links and comments). 5060 and 5061 are refused by browsers.
func portFor(abs string) int {
	sum := sha1.Sum([]byte(abs))
	n := new(big.Int).SetBytes(sum[:])
	port := 4400 + int(new(big.Int).Mod(n, big.NewInt(1500)).Int64())
	if port == 5060 || port == 5061 {
		port += 2
	}
	return port
}

// target is what `open` reviews: the folder it serves and the page to show.
type target struct {
	arg    string // the resolved argument: its hash gives the port
	folder string
	page   string // URL path: "/" for a folder, "/report.html" for a file
}

func resolveTarget(p string) (target, error) {
	abs, err := filepath.Abs(expandHome(p))
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return target{}, fmt.Errorf("%s: no such file or folder", p)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return target{}, err
	}
	if info.IsDir() {
		if _, err := os.Stat(filepath.Join(abs, "index.html")); err != nil {
			return target{}, fmt.Errorf("%s has no index.html: open one of its pages instead", p)
		}
		return target{arg: abs, folder: abs, page: "/"}, nil
	}
	if strings.HasPrefix(filepath.Base(abs), ".") {
		return target{}, fmt.Errorf("%s is a hidden file: it can't be served", p)
	}
	return target{arg: abs, folder: filepath.Dir(abs), page: "/" + filepath.Base(abs)}, nil
}

func localOrigin(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }

// openReview is `redpencil open`.
func openReview(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	port := fs.Int("port", 0, "")
	thread := fs.String("thread", "", "")
	prompt := fs.String("prompt", "", "")
	noBrowser := fs.Bool("no-browser", false, "")
	idle := fs.Int("idle", defaultIdle, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: redpencil open <page.html | folder> [--port N] [--thread ID] [--prompt FILE] [--no-browser] [--idle SECONDS]")
	}
	t, err := resolveTarget(pos[0])
	if err != nil {
		return err
	}
	th := *thread
	if th == "" {
		th = os.Getenv("T3CODE_THREAD_ID")
	}
	if th != "" && !validThread(th) {
		return fmt.Errorf("%s is not a T3 Code thread id", th)
	}
	pr := ""
	if *prompt != "" {
		if pr, err = filepath.Abs(expandHome(*prompt)); err == nil {
			_, err = os.ReadFile(pr)
		}
		if err != nil {
			return fmt.Errorf("%s: the prompt file can't be read", *prompt)
		}
	}

	ports := []int{*port}
	if *port == 0 { // the page's own port, or the next free ones
		ports = nil
		for p := portFor(t.arg); len(ports) < 10; p++ {
			if p != 5060 && p != 5061 {
				ports = append(ports, p)
			}
		}
	}
	var url string
	for _, p := range ports {
		o := localOrigin(p)
		s, running := probe(o)
		if running && s.Folder == t.folder && s.Redpencil == version {
			if err := reuse(o, t, th, pr); err != nil {
				return err
			}
			url = o + t.page
			break
		}
		if running && s.Folder == t.folder { // an older redpencil: replace it
			stopPID(s.PID)
			waitFree(p)
		} else if running || !portFree(p) {
			continue
		}
		if err := startServer(p, t, th, pr, *idle); err != nil {
			return err
		}
		url = o + t.page
		break
	}
	if url == "" {
		return fmt.Errorf("port %d is taken by another program: pick one with --port", ports[0])
	}
	fmt.Fprintf(stdout, "Review open at %s\n", url)
	if !*noBrowser {
		openBrowser(url)
	}
	return nil
}

// reuse points a running review at the page, thread and prompt of this open.
func reuse(o string, t target, thread, prompt string) error {
	return withRegistry(func(items []served) ([]served, bool) {
		for i := range items {
			if items[i].Origin == o {
				items[i].Page = t.page
				if thread != "" {
					items[i].Thread = &thread
				}
				if prompt != "" {
					items[i].Prompt = prompt
				}
				return items, true
			}
		}
		return items, false
	})
}

// startServer runs `redpencil serve` detached and waits until it answers.
func startServer(port int, t target, thread, prompt string, idle int) error {
	bin, err := selfPath()
	if err != nil {
		return err
	}
	args := []string{"serve", t.folder, "--port", strconv.Itoa(port), "--page", t.page, "--idle", strconv.Itoa(idle)}
	if thread != "" {
		args = append(args, "--thread", thread)
	}
	if prompt != "" {
		args = append(args, "--prompt", prompt)
	}
	logFile := filepath.Join(filepath.Dir(logPath()), "serve.log")
	if err := os.MkdirAll(filepath.Dir(logFile), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	cmd := exec.Command(bin, args...)
	cmd.Stdout, cmd.Stderr = out, out
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if s, ok := probe(localOrigin(port)); ok && s.Folder == t.folder {
			return nil // left running; the goroutine above waits for it (Release would race with Wait)
		}
		select {
		case <-exited:
			return fmt.Errorf("the review server didn't start: see %s", logFile)
		case <-time.After(50 * time.Millisecond):
		}
	}
	return fmt.Errorf("the review server didn't answer: see %s", logFile)
}

func portFree(port int) bool {
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

func waitFree(port int) {
	for i := 0; i < 50 && !portFree(port); i++ {
		time.Sleep(100 * time.Millisecond)
	}
}

func stopPID(pid int) {
	if pid > 0 && pid != os.Getpid() {
		terminate(pid)
	}
}

func openBrowser(url string) {
	cmd := browserCommand(url)
	if err := cmd.Start(); err == nil {
		go cmd.Wait()
	}
}

// closeReview is `redpencil close <path>`: stops the review servers of that
// page or folder.
func closeReview(args []string, stdout io.Writer) error {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return errors.New("usage: redpencil close <page.html | folder>")
	}
	abs, err := filepath.Abs(expandHome(args[0]))
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return fmt.Errorf("%s: no such file or folder", args[0])
	}
	folder := abs
	if !isDir(abs) {
		folder = filepath.Dir(abs)
	}
	closed := 0
	for _, it := range liveServed() {
		if it.Folder != folder {
			continue
		}
		s, ok := probe(it.Origin)
		if !ok {
			continue
		}
		stopPID(s.PID)
		// wait until it has stopped and cleaned up (it unregisters itself)
		for i := 0; i < 50; i++ {
			if _, up := probe(it.Origin); !up && !alive(s.PID) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		unregister(it.Origin, it.PID)
		fmt.Fprintf(stdout, "Review closed: %s\n", it.Origin)
		closed++
	}
	if closed == 0 {
		fmt.Fprintf(stdout, "No review open for %s\n", args[0])
	}
	return nil
}

// serveCmd is the hidden `redpencil serve`, started by open.
func serveCmd(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.Int("port", 0, "")
	page := fs.String("page", "/", "")
	thread := fs.String("thread", "", "")
	prompt := fs.String("prompt", "", "")
	idle := fs.Int("idle", defaultIdle, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || *port == 0 {
		return errors.New("usage: redpencil serve <folder> --port N [--page P] [--thread ID] [--prompt FILE] [--idle SECONDS]")
	}
	folder, err := filepath.EvalSymlinks(pos[0])
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(*port))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	var th *string
	if *thread != "" {
		th = thread
	}
	logger := log.New(os.Stderr, "redpencil serve ", log.LstdFlags)
	return serveReview(ctx, ln, reviewConfig{folder: folder, page: *page, thread: th, prompt: *prompt,
		idle: time.Duration(*idle) * time.Second, log: logger})
}

type reviewConfig struct {
	folder string
	page   string
	thread *string
	prompt string
	idle   time.Duration
	log    *log.Logger
}

// serveReview serves the folder on ln until ctx ends or nobody has made a
// request for cfg.idle; its registry entry lives as long as it does.
func serveReview(ctx context.Context, ln net.Listener, cfg reviewConfig) error {
	port := ln.Addr().(*net.TCPAddr).Port
	o := localOrigin(port)
	h := newReviewHandler(cfg.folder, cfg.page, port)
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	entry := served{Origin: o, Folder: cfg.folder, Thread: cfg.thread, Page: cfg.page, Prompt: cfg.prompt,
		Started: time.Now().UTC().Format(time.RFC3339), PID: os.Getpid()}
	if err := register(entry); err != nil {
		ln.Close()
		return err
	}
	defer unregister(o, entry.PID)
	cfg.log.Printf("serving %s at %s", cfg.folder, o)

	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	tick := cfg.idle / 4
	tick = min(max(tick, 50*time.Millisecond), 30*time.Second)
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			cfg.log.Printf("stopped %s", o)
			return shutdown(srv)
		case <-ticker.C:
			if time.Since(h.lastSeen()) > cfg.idle {
				cfg.log.Printf("stopped %s: unused for %s", o, cfg.idle)
				return shutdown(srv)
			}
		}
	}
}

func shutdown(srv *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

// reviewHandler serves a folder to this computer only: no hidden files, no
// links out of the folder, no directory listings, never cached.
type reviewHandler struct {
	folder string
	page   string
	port   int
	seen   atomic.Int64
}

func newReviewHandler(folder, page string, port int) *reviewHandler {
	h := &reviewHandler{folder: folder, page: page, port: port}
	h.seen.Store(time.Now().UnixNano())
	return h
}

func (h *reviewHandler) lastSeen() time.Time { return time.Unix(0, h.seen.Load()) }

func (h *reviewHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.seen.Store(time.Now().UnixNano())
	p := strconv.Itoa(h.port)
	if r.Host != "127.0.0.1:"+p && r.Host != "localhost:"+p { // DNS rebinding
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == "/__redpencil" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"redpencil": version, "folder": h.folder, "page": h.page, "pid": os.Getpid()})
		return
	}
	if r.URL.Path == "/" && h.page != "/" {
		http.Redirect(w, r, h.page, http.StatusFound)
		return
	}
	f, ok := h.resolve(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(f)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if info.IsDir() {
		if !strings.HasSuffix(r.URL.Path, "/") { // relative links need the slash
			http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
			return
		}
		// the index goes through the same checks: it may be a link out too
		if f, ok = h.resolve(path.Join(r.URL.Path, "index.html")); !ok {
			http.NotFound(w, r)
			return
		}
		if info, err = os.Stat(f); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
	}
	file, err := os.Open(f)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	http.ServeContent(w, r, info.Name(), time.Time{}, file)
}

// resolve maps a URL path to a file inside the folder: no part may start
// with a dot (.review, .git, .env) and symbolic links may not lead out.
func (h *reviewHandler) resolve(urlPath string) (string, bool) {
	clean := path.Clean("/" + urlPath)
	for _, part := range strings.Split(clean, "/") {
		if strings.HasPrefix(part, ".") {
			return "", false
		}
	}
	real, err := filepath.EvalSymlinks(filepath.Join(h.folder, filepath.FromSlash(clean)))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(h.folder, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(part, ".") && part != "." {
			return "", false
		}
	}
	return real, true
}

// parseInterspersed parses flags placed before or after the positional
// arguments, like `open report.html --no-browser`.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		if args[0] == "--" {
			return append(pos, args[1:]...), nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}
