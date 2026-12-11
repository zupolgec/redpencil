package main

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const maxSuggestions = 5

// suggest guesses where the source of a local site lives: for <name>.test or
// <name>.localhost, ~/Herd/<name>, ~/Sites/<name>, then folders called <name>
// up to 3 levels under ~/dev, ~/code, ~/Projects and ~/src.
func suggest(origin string) []string {
	found := []string{}
	name := siteName(origin)
	home, err := os.UserHomeDir()
	if name == "" || err != nil {
		return found
	}
	seen := map[string]bool{}
	add := func(p string) bool {
		if !seen[p] && isDir(p) {
			seen[p] = true
			found = append(found, p)
		}
		return len(found) >= maxSuggestions
	}
	for _, d := range []string{"Herd", "Sites"} {
		if add(filepath.Join(home, d, name)) {
			return found
		}
	}
	for _, d := range []string{"dev", "code", "Projects", "src"} {
		if search(filepath.Join(home, d), name, 3, add) {
			return found
		}
	}
	return found
}

// siteName is <name> in <name>.test or <name>.localhost, else "".
func siteName(origin string) string {
	u, err := url.Parse(origin)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	for _, tld := range []string{".test", ".localhost"} {
		if name, ok := strings.CutSuffix(host, tld); ok && name != "" {
			return name
		}
	}
	return ""
}

// search looks for folders called name inside dir, depth levels down at most.
// add returns true when there are enough suggestions.
func search(dir, name string, depth int, add func(string) bool) bool {
	if depth == 0 {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if e.Name() == name && add(p) {
			return true
		}
	}
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() || strings.HasPrefix(n, ".") || n == "node_modules" || n == "vendor" || n == name {
			continue
		}
		if search(filepath.Join(dir, n), name, depth-1, add) {
			return true
		}
	}
	return false
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
