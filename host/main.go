// Command redpencil is the native messaging host of the redpencil extension:
// it saves page comments in the source folder of a site, hands them to a
// T3 Code thread and reports the agent's outcomes back to the browser.
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const usage = `redpencil %s: the bridge between the redpencil extension and your agent.

Usage:
  redpencil open <page.html | folder> [--port N] [--thread ID] [--prompt FILE] [--no-browser] [--idle SECONDS]
  redpencil close <page.html | folder>
  redpencil install [--extension-id ID]... [--dir DIR]
  redpencil uninstall [--dir DIR]
  redpencil version

Chrome starts it by itself once installed.
`

func main() {
	args := os.Args[1:]
	if len(args) > 0 && strings.HasPrefix(args[0], "chrome-extension://") {
		os.Exit(runHost())
	}
	var err error
	switch {
	case len(args) > 0 && args[0] == "open":
		err = openReview(args[1:], os.Stdout)
	case len(args) > 0 && args[0] == "close":
		err = closeReview(args[1:], os.Stdout)
	case len(args) > 0 && args[0] == "serve": // started by open, in the background
		err = serveCmd(args[1:])
	case len(args) > 0 && args[0] == "install":
		err = install(args[1:], os.Stdout)
	case len(args) > 0 && args[0] == "uninstall":
		err = uninstall(args[1:], os.Stdout)
	case len(args) > 0 && (args[0] == "version" || args[0] == "--version"):
		fmt.Println(version)
	default:
		fmt.Fprintf(os.Stderr, usage, version)
		if len(args) > 0 && args[0] != "help" && args[0] != "--help" && args[0] != "-h" {
			os.Exit(2)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "redpencil:", err)
		os.Exit(1)
	}
}

// runHost talks to the extension on stdin/stdout. Logs never go to stdout.
func runHost() int {
	logger, closeLog := openLog()
	defer closeLog()
	logger.Printf("started %s for %s", version, os.Args[1])
	if err := newHost(os.Stdout, logger).serve(os.Stdin); err != nil {
		logger.Printf("stopped: %v", err)
		return 1
	}
	logger.Printf("stopped: the extension closed the connection")
	return 0
}

// logPath is ~/Library/Logs/redpencil/host.log on macOS, else
// ~/.cache/redpencil/host.log (or under XDG_CACHE_HOME).
func logPath() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Logs", "redpencil", "host.log")
	}
	if cache, err := os.UserCacheDir(); err == nil {
		return filepath.Join(cache, "redpencil", "host.log")
	}
	return filepath.Join(home, ".cache", "redpencil", "host.log")
}

func openLog() (*log.Logger, func()) {
	var w io.Writer = os.Stderr
	closeLog := func() {}
	p := logPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			w = io.MultiWriter(os.Stderr, f)
			closeLog = func() { f.Close() }
		}
	}
	return log.New(w, "redpencil ", log.LstdFlags), closeLog
}
