package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Project is a folder the side panel offers for the source of a site.
type Project struct {
	Title  string `json:"title"`
	Folder string `json:"folder"`
}

// projectChoices puts the folders guessed for the site first (named as in T3
// if they are a T3 project), then the other T3 projects as they come.
func projectChoices(suggested []string, t3 []Project) []Project {
	titles := map[string]string{}
	for _, p := range t3 {
		titles[filepath.Clean(p.Folder)] = p.Title
	}
	out := []Project{}
	seen := map[string]bool{}
	add := func(title, folder string) {
		k := filepath.Clean(folder)
		if seen[k] {
			return
		}
		seen[k] = true
		if t, ok := titles[k]; ok {
			title = t
		}
		out = append(out, Project{Title: title, Folder: folder})
	}
	for _, f := range suggested {
		add(baseName(f), f)
	}
	for _, p := range t3 {
		add(p.Title, p.Folder)
	}
	return out
}

// t3Home is T3 Code's data folder: T3CODE_HOME, else ~/.t3.
func t3Home() string {
	if h := os.Getenv("T3CODE_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".t3")
}

// t3Projects lists the T3 Code projects, most recently updated first, with
// folders that exist and are not T3's own (its "No project" scratch folder).
//
// The t3 command has no way to list projects, so this reads T3's private
// state database (userdata/statev2.sqlite, before it state.sqlite) through
// the sqlite3 command, read-only. Its tables are T3's own business and may
// change: any failure gives no projects, and the side panel still takes a
// typed folder.
func t3Projects() ([]Project, error) {
	base := t3Home()
	if base == "" {
		return nil, fmt.Errorf("no home folder")
	}
	db := ""
	for _, name := range []string{"statev2.sqlite", "state.sqlite"} {
		if p := filepath.Join(base, "userdata", name); fileExists(p) {
			db = p
			break
		}
	}
	if db == "" {
		return nil, nil // T3 Code is not here, or has never run
	}
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		return nil, fmt.Errorf("T3 projects: no sqlite3 command")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-readonly", "-json", "-cmd", ".timeout 2000", db,
		"select title, workspace_root from projection_projects where deleted_at is null order by updated_at desc")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("T3 projects from %s: %w: %s", db, err, strings.TrimSpace(errOut.String()))
	}
	var rows []struct {
		Title string `json:"title"`
		Root  string `json:"workspace_root"`
	}
	if text := bytes.TrimSpace(out.Bytes()); len(text) > 0 { // no rows: no output
		if err := json.Unmarshal(text, &rows); err != nil {
			return nil, fmt.Errorf("T3 projects from %s: %w", db, err)
		}
	}
	own := filepath.Clean(base) + string(filepath.Separator)
	list := []Project{}
	for _, r := range rows {
		root := filepath.Clean(r.Root)
		if r.Root == "" || strings.HasPrefix(root+string(filepath.Separator), own) || !isDir(root) {
			continue
		}
		title := r.Title
		if title == "" {
			title = baseName(root)
		}
		list = append(list, Project{Title: title, Folder: root})
	}
	return list, nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
