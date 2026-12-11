package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// t3State writes a T3 Code state database like T3's own (the columns we read,
// plus one we don't) with the real sqlite3, at <t3home>/userdata/<name>.
func t3State(t *testing.T, t3home, name string, rows [][4]string) {
	t.Helper()
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 is not installed")
	}
	db := filepath.Join(t3home, "userdata", name)
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	sql := []string{`create table projection_projects (project_id text primary key, title text not null,
		workspace_root text not null, scripts_json text not null default '[]', created_at text not null default '',
		updated_at text not null, deleted_at text);`}
	for i, r := range rows {
		deleted := "null"
		if r[3] != "" {
			deleted = "'" + r[3] + "'"
		}
		sql = append(sql, fmt.Sprintf("insert into projection_projects (project_id, title, workspace_root, updated_at, deleted_at) values ('p%d', '%s', '%s', '%s', %s);",
			i, strings.ReplaceAll(r[0], "'", "''"), r[1], r[2], deleted))
	}
	cmd := exec.Command(bin, db)
	cmd.Stdin = strings.NewReader(strings.Join(sql, "\n"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v: %s", err, out)
	}
}

func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func projectsOf(r map[string]any) string {
	var b strings.Builder
	list, _ := r["projects"].([]any)
	for _, p := range list {
		m := p.(map[string]any)
		fmt.Fprintf(&b, "%s=%s\n", m["title"], m["folder"])
	}
	return b.String()
}

func TestSuggestListsT3Projects(t *testing.T) {
	setup(t)
	home := os.Getenv("HOME")
	t3home := filepath.Join(t.TempDir(), "t3")
	t.Setenv("T3CODE_HOME", t3home)
	herd, code := filepath.Join(home, "Herd/sito"), filepath.Join(home, "code/sito")
	shop, blog := filepath.Join(home, "dev/shop"), filepath.Join(home, "dev/blog")
	scratch := filepath.Join(t3home, "scratch")
	mkdirs(t, herd, code, shop, blog, scratch, filepath.Join(home, "dev/old"))
	t3State(t, t3home, "statev2.sqlite", [][4]string{
		{"Blog", blog, "2026-12-01T10:00:00.000Z", ""},
		{"Shop's admin", shop, "2026-12-10T10:00:00.000Z", ""},
		{"Old", filepath.Join(home, "dev/old"), "2026-12-11T10:00:00.000Z", "2026-12-11T11:00:00.000Z"}, // deleted
		{"Gone", filepath.Join(home, "dev/gone"), "2026-12-09T10:00:00.000Z", ""},                       // no folder
		{"No project", scratch, "2026-12-11T09:00:00.000Z", ""},                                         // T3's own
		{"Sito Herd", herd, "2026-11-01T10:00:00.000Z", ""},
	})
	c := startHost(t, time.Second)
	r := c.ok(map[string]any{"type": "suggest", "origin": "https://sito.test"})
	// the folders guessed for the site first (with their T3 name if they are a project), then
	// the T3 projects, most recently updated first
	want := fmt.Sprintf("Sito Herd=%s\nsito=%s\nShop's admin=%s\nBlog=%s\n", herd, code, shop, blog)
	if got := projectsOf(r); got != want {
		t.Fatalf("projects:\n%s\nwant:\n%s", got, want)
	}
	if fmt.Sprint(r["folders"]) != fmt.Sprint([]any{herd, code}) {
		t.Fatalf("folders unchanged for older extensions: %v", r["folders"])
	}
	// a public site: no guess, only the projects
	r = c.ok(map[string]any{"type": "suggest", "origin": "https://example.com"})
	if got := projectsOf(r); !strings.HasPrefix(got, "Shop's admin=") {
		t.Fatalf("public site: %s", got)
	}
}

func TestT3ProjectsPreferTheCurrentState(t *testing.T) {
	setup(t)
	home := os.Getenv("HOME")
	now, before := filepath.Join(home, "now"), filepath.Join(home, "before")
	mkdirs(t, now, before)
	t3home := filepath.Join(home, ".t3") // no T3CODE_HOME: T3's default under HOME
	t3State(t, t3home, "state.sqlite", [][4]string{{"Before", before, "2026-10-01T10:00:00.000Z", ""}})
	c := startHost(t, time.Second)
	r := c.ok(map[string]any{"type": "suggest", "origin": "https://example.com"})
	if got := projectsOf(r); got != "Before="+before+"\n" {
		t.Fatalf("only the old state: %s", got)
	}
	t3State(t, t3home, "statev2.sqlite", [][4]string{{"Now", now, "2026-12-01T10:00:00.000Z", ""}})
	r = c.ok(map[string]any{"type": "suggest", "origin": "https://example.com"})
	if got := projectsOf(r); got != "Now="+now+"\n" {
		t.Fatalf("statev2 wins: %s", got)
	}
}

func TestT3ProjectsMissingIsQuiet(t *testing.T) {
	setup(t)
	home := os.Getenv("HOME")
	mkdirs(t, filepath.Join(home, "Herd/sito"))
	t3home := filepath.Join(t.TempDir(), "t3")
	t.Setenv("T3CODE_HOME", t3home)

	// no database
	c := startHost(t, time.Second)
	r := c.ok(map[string]any{"type": "suggest", "origin": "https://sito.test"})
	if got := projectsOf(r); got != "sito="+filepath.Join(home, "Herd/sito")+"\n" {
		t.Fatalf("no T3 state: %s", got)
	}
	r = c.ok(map[string]any{"type": "suggest", "origin": "https://example.com"})
	if list, ok := r["projects"].([]any); !ok || len(list) != 0 {
		t.Fatalf("want an empty list, got %#v", r["projects"])
	}

	// T3 changed its tables
	t3State(t, t3home, "statev2.sqlite", nil)
	db := filepath.Join(t3home, "userdata", "statev2.sqlite")
	if out, err := exec.Command("sqlite3", db, "alter table projection_projects rename column workspace_root to root").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	r = c.ok(map[string]any{"type": "suggest", "origin": "https://example.com"})
	if list, ok := r["projects"].([]any); !ok || len(list) != 0 {
		t.Fatalf("changed schema: %#v", r["projects"])
	}

	// no sqlite3
	os.Remove(db)
	t3State(t, t3home, "statev2.sqlite", [][4]string{{"X", home, "2026-12-01", ""}})
	if r = c.ok(map[string]any{"type": "suggest", "origin": "https://example.com"}); projectsOf(r) != "X="+home+"\n" {
		t.Fatalf("readable again: %s", projectsOf(r))
	}
	t.Setenv("PATH", t.TempDir())
	r = c.ok(map[string]any{"type": "suggest", "origin": "https://example.com"})
	if list, ok := r["projects"].([]any); !ok || len(list) != 0 {
		t.Fatalf("no sqlite3: %#v", r["projects"])
	}
}
