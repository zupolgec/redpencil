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

// gitRepo makes a repository with one commit; the site lives in its "site" folder.
func gitRepo(t *testing.T) (repo, folder string) {
	t.Helper()
	repo = t.TempDir()
	folder = filepath.Join(repo, "site")
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Old title</h1>\n<p>Body</p>\n")
	writeFile(t, filepath.Join(folder, "style.css"), "h1 { color: red; }\n")
	writeFile(t, filepath.Join(repo, ".gitignore"), "*.log\n")
	writeFile(t, filepath.Join(repo, "README"), "repo\n")
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "-A")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "first")
	// work in progress the user has: one staged change, one not, one untracked
	writeFile(t, filepath.Join(repo, "README"), "repo, staged\n")
	git(t, repo, "add", "README")
	writeFile(t, filepath.Join(folder, "style.css"), "h1 { color: blue; }\n")
	writeFile(t, filepath.Join(folder, "notes.txt"), "mine\n")
	writeFile(t, filepath.Join(folder, "debug.log"), "ignored\n")
	return repo, folder
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// repoState is what the user sees of the repository: status, staged diff, HEAD, branches.
func repoState(t *testing.T, repo string) string {
	var status []string // .review/ is ours, new and untracked: left out
	for _, l := range strings.Split(git(t, repo, "status", "--porcelain=v1", "--untracked-files=all"), "\n") {
		if !strings.Contains(l, ".review/") {
			status = append(status, l)
		}
	}
	return strings.Join(status, "\n") + git(t, repo, "ls-files", "--stage") +
		git(t, repo, "diff", "--cached") + git(t, repo, "rev-parse", "HEAD") +
		git(t, repo, "for-each-ref") + git(t, repo, "stash", "list")
}

// sendAndWork sends a comment, then the agent says working, edits, says done.
func sendAndWork(t *testing.T, c *client, folder, id string, edit func()) {
	t.Helper()
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": "t-old", "comments": []any{comment(id, "/", "Shorter title")}})
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
	outcome := filepath.Join(folder, ".review", "outcomes", id+".json")
	writeFile(t, outcome, `{"status": "working"}`)
	if o := c.outcome(); o["status"] != "working" {
		t.Fatalf("outcome: %v", o)
	}
	edit()
	writeFile(t, outcome, `{"status": "done", "reply": "Shortened."}`)
	if o := c.outcome(); o["status"] != "done" {
		t.Fatalf("outcome: %v", o)
	}
}

func storedComment(t *testing.T, folder, id string) map[string]any {
	t.Helper()
	var stored []map[string]any
	readJSON(t, filepath.Join(folder, ".review", "comments.json"), &stored)
	for _, s := range stored {
		if s["id"] == id {
			return s
		}
	}
	t.Fatalf("no comment %s in %v", id, stored)
	return nil
}

func TestSnapshotsLeaveTheRepositoryAlone(t *testing.T) {
	setup(t)
	repo, folder := gitRepo(t)
	state := repoState(t, repo)
	objects := git(t, repo, "count-objects", "-v")
	same := func(when string) {
		if got := repoState(t, repo); got != state {
			t.Fatalf("the repository changed %s:\nbefore:\n%s\nafter:\n%s", when, state, got)
		}
	}
	c := startHost(t, 20*time.Millisecond)
	sendAndWork(t, c, folder, "aaaa1111", func() {
		same("at send and working")
		writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title</h1>\n<p>Body</p>\n")
		state = repoState(t, repo) // the agent's edit
	})
	same("when done")
	if got := git(t, repo, "count-objects", "-v"); got != objects {
		t.Fatalf("objects written into the user's repository:\n%s\nwas:\n%s", got, objects)
	}
	s := storedComment(t, folder, "aaaa1111")
	before, _ := s["before"].(string)
	after, _ := s["after"].(string)
	if len(before) != 40 || len(after) != 40 || before == after {
		t.Fatalf("before %q, after %q", before, after)
	}
	// the snapshots live in a private repository under HOME and hold the folder's
	// files, uncommitted work included, without redpencil's own
	shadow := shadowDir(folder)
	if !strings.HasPrefix(shadow, os.Getenv("HOME")) {
		t.Fatalf("shadow repository outside HOME: %s", shadow)
	}
	files := git(t, folder, "--git-dir="+shadow, "ls-tree", "-r", "--name-only", before)
	for _, want := range []string{"notes.txt", "style.css", "index.html"} {
		if !strings.Contains(files, want) {
			t.Errorf("before lacks %s:\n%s", want, files)
		}
	}
	if strings.Contains(files, ".review") {
		t.Errorf("before has .review:\n%s", files)
	}
	if got := git(t, folder, "--git-dir="+shadow, "show", before+":style.css"); got != "h1 { color: blue; }\n" {
		t.Fatalf("before style.css: %q", got)
	}
	diff := git(t, folder, "--git-dir="+shadow, "diff", "--name-only", before, after)
	if diff != "index.html\n" {
		t.Fatalf("before → after: %q", diff)
	}
}

// siteFiles fills folder with a small site, its own .gitignore and files the
// snapshots must leave out (ignored, heavy, too big).
func siteFiles(t *testing.T, folder string) {
	t.Helper()
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Old title</h1>\n<p>Body</p>\n")
	writeFile(t, filepath.Join(folder, "style.css"), "h1 { color: blue; }\n")
	writeFile(t, filepath.Join(folder, "notes.txt"), "mine\n")
	writeFile(t, filepath.Join(folder, "img", "logo.svg"), "<svg/>\n")
	writeFile(t, filepath.Join(folder, ".gitignore"), "*.tmp\n")
	writeFile(t, filepath.Join(folder, "cache.tmp"), "ignored\n")
	writeFile(t, filepath.Join(folder, "node_modules", "x", "index.js"), "heavy\n")
	writeFile(t, filepath.Join(folder, "big.bin"), strings.Repeat("x", 6<<20))
}

// TestUndoRestoresFiles: undo works the same whether the folder is tracked by
// git, ignored by the repository it is in, or in no repository at all.
func TestUndoRestoresFiles(t *testing.T) {
	cases := map[string]func(t *testing.T) (repo, folder string){
		"tracked": func(t *testing.T) (string, string) {
			repo := t.TempDir()
			folder := filepath.Join(repo, "site")
			siteFiles(t, folder)
			git(t, repo, "init", "-q", "-b", "main")
			git(t, repo, "add", "-A")
			git(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "first")
			return repo, folder
		},
		"gitignored": func(t *testing.T) (string, string) {
			repo := t.TempDir()
			folder := filepath.Join(repo, "examples", "site")
			siteFiles(t, folder)
			writeFile(t, filepath.Join(repo, ".gitignore"), "examples/\n")
			writeFile(t, filepath.Join(repo, "README"), "repo\n")
			git(t, repo, "init", "-q", "-b", "main")
			git(t, repo, "add", "-A")
			git(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "first")
			return repo, folder
		},
		"no git": func(t *testing.T) (string, string) {
			folder := filepath.Join(t.TempDir(), "site")
			siteFiles(t, folder)
			return "", folder
		},
	}
	for name, make := range cases {
		t.Run(name, func(t *testing.T) {
			fake := setup(t)
			repo, folder := make(t)
			// what the user has in the repository besides the files: index, refs, objects
			refs := func() string {
				return git(t, repo, "ls-files", "--stage") + git(t, repo, "rev-parse", "HEAD") +
					git(t, repo, "for-each-ref") + git(t, repo, "stash", "list") + git(t, repo, "count-objects", "-v")
			}
			state := ""
			if repo != "" {
				state = refs()
			}
			c := startHost(t, 20*time.Millisecond)
			sendAndWork(t, c, folder, "aaaa1111", func() {
				writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title</h1>\n<p>Body</p>\n")
				writeFile(t, filepath.Join(folder, "css", "new.css"), "p { margin: 0; }\n")
				os.Remove(filepath.Join(folder, "notes.txt"))
				os.Remove(filepath.Join(folder, "img", "logo.svg"))
			})
			sendAndWork(t, c, folder, "bbbb2222", func() {
				writeFile(t, filepath.Join(folder, "style.css"), "h1 { color: green; }\n")
			})
			// the user's own files, made after the change: not part of it
			writeFile(t, filepath.Join(folder, "draft.txt"), "draft\n")
			writeFile(t, filepath.Join(folder, "cache.tmp"), "changed\n")
			writeFile(t, filepath.Join(folder, "node_modules", "x", "index.js"), "changed\n")

			r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
			if r["undone"] != true || r["asked"] != nil {
				t.Fatalf("undo: %v", r)
			}
			want := map[string]string{
				"index.html":              "<h1>Old title</h1>\n<p>Body</p>\n",
				"notes.txt":               "mine\n",
				"img/logo.svg":            "<svg/>\n",
				"style.css":               "h1 { color: green; }\n",
				"draft.txt":               "draft\n",
				"cache.tmp":               "changed\n",
				"node_modules/x/index.js": "changed\n",
			}
			for p, text := range want {
				if got := readText(t, filepath.Join(folder, p)); got != text {
					t.Errorf("%s: %q, want %q", p, got, text)
				}
			}
			if info, err := os.Stat(filepath.Join(folder, "big.bin")); err != nil || info.Size() != 6<<20 {
				t.Errorf("big.bin: %v", err)
			}
			if _, err := os.Stat(filepath.Join(folder, "css", "new.css")); !os.IsNotExist(err) {
				t.Error("the file the agent added must go")
			}
			if repo != "" {
				if got := refs(); got != state {
					t.Errorf("the repository changed:\n%s\nwas:\n%s", got, state)
				}
			}
			if !strings.HasPrefix(shadowDir(folder), os.Getenv("HOME")) {
				t.Errorf("shadow repository outside HOME: %s", shadowDir(folder))
			}
			if s := storedComment(t, folder, "aaaa1111"); s["status"] != "undone" {
				t.Errorf("stored: %v", s)
			}
			if _, err := os.Stat(filepath.Join(fake, "stdin-send")); err == nil &&
				strings.Contains(readText(t, filepath.Join(fake, "stdin-send")), "Undo your change") {
				t.Error("no agent needed")
			}
		})
	}
}

func TestSnapshotGivesUpOnHugeFolders(t *testing.T) {
	fake := setup(t)
	old := maxSnapshotFiles
	maxSnapshotFiles = 5
	t.Cleanup(func() { maxSnapshotFiles = old })
	folder := t.TempDir()
	for i := 0; i < 10; i++ {
		writeFile(t, filepath.Join(folder, "p", fmt.Sprintf("%d.html", i)), "x\n")
	}
	c := startHost(t, 20*time.Millisecond)
	sendAndWork(t, c, folder, "aaaa1111", func() {
		writeFile(t, filepath.Join(folder, "p", "0.html"), "y\n")
	})
	if s := storedComment(t, folder, "aaaa1111"); s["before"] != nil || s["after"] != nil {
		t.Fatalf("no snapshots of a huge folder: %v", s)
	}
	r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
	if r["undone"] != false || r["asked"] != true {
		t.Fatalf("undo: %v", r)
	}
	if !strings.Contains(readText(t, filepath.Join(fake, "stdin-send")), "Undo your change for comment aaaa1111") {
		t.Fatal("the agent should be asked")
	}
}

func TestSnapshotAtSendWithoutWorking(t *testing.T) {
	setup(t)
	_, folder := gitRepo(t)
	c := startHost(t, 20*time.Millisecond)
	c.ok(map[string]any{"type": "send", "folder": folder, "origin": "https://sito.test",
		"thread": "t-old", "comments": []any{comment("aaaa1111", "/", "Shorter title")}})
	if b, _ := storedComment(t, folder, "aaaa1111")["before"].(string); len(b) != 40 {
		t.Fatalf("before at send: %q", b)
	}
	c.ok(map[string]any{"type": "watch", "folders": []any{folder}})
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title</h1>\n<p>Body</p>\n")
	writeFile(t, filepath.Join(folder, ".review", "outcomes", "aaaa1111.json"), `{"status": "done", "reply": "Done."}`)
	c.outcome()
	r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
	if r["undone"] != true {
		t.Fatalf("undo: %v", r)
	}
	if got := readText(t, filepath.Join(folder, "index.html")); got != "<h1>Old title</h1>\n<p>Body</p>\n" {
		t.Fatalf("index.html: %q", got)
	}
}

func TestUndoRevertsOnlyThatComment(t *testing.T) {
	fake := setup(t)
	repo, folder := gitRepo(t)
	c := startHost(t, 20*time.Millisecond)
	sendAndWork(t, c, folder, "aaaa1111", func() {
		writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title</h1>\n<p>Body</p>\n")
		writeFile(t, filepath.Join(folder, "new.css"), "p { margin: 0; }\n")
		os.Remove(filepath.Join(folder, "notes.txt"))
	})
	sendAndWork(t, c, folder, "bbbb2222", func() {
		writeFile(t, filepath.Join(folder, "style.css"), "h1 { color: green; }\n")
	})
	refs := func() string {
		return git(t, repo, "ls-files", "--stage") + git(t, repo, "rev-parse", "HEAD") + git(t, repo, "for-each-ref")
	}
	state := refs()

	r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
	if r["undone"] != true || r["asked"] != nil {
		t.Fatalf("undo: %v", r)
	}
	if got := readText(t, filepath.Join(folder, "index.html")); got != "<h1>Old title</h1>\n<p>Body</p>\n" {
		t.Fatalf("index.html: %q", got)
	}
	if _, err := os.Stat(filepath.Join(folder, "new.css")); !os.IsNotExist(err) {
		t.Fatal("the file the agent added must go")
	}
	if got := readText(t, filepath.Join(folder, "notes.txt")); got != "mine\n" {
		t.Fatalf("the file the agent removed must come back: %q", got)
	}
	if got := readText(t, filepath.Join(folder, "style.css")); got != "h1 { color: green; }\n" {
		t.Fatalf("the later change must stay: %q", got)
	}
	if got := readText(t, filepath.Join(folder, "debug.log")); got != "ignored\n" {
		t.Fatalf("ignored files stay: %q", got)
	}
	// index, HEAD and branches as they were; only the working tree went back
	if got := refs(); got != state {
		t.Fatalf("index or refs changed:\n%s\nwas:\n%s", got, state)
	}
	// pushed before the answer
	o := c.pushes[len(c.pushes)-1]
	if o["type"] != "outcome" || o["id"] != "aaaa1111" || o["status"] != "undone" || o["folder"] != folder {
		t.Fatalf("push: %v", c.pushes)
	}
	s := storedComment(t, folder, "aaaa1111")
	if s["status"] != "undone" || s["reply"] != "Shortened." {
		t.Fatalf("stored: %v", s)
	}
	if storedComment(t, folder, "bbbb2222")["status"] != "done" {
		t.Fatal("the other comment stays done")
	}
	if _, err := os.Stat(filepath.Join(fake, "argv-send")); err == nil {
		if strings.Contains(readText(t, filepath.Join(fake, "stdin-send")), "Undo your change") {
			t.Fatal("no agent needed: " + readText(t, filepath.Join(fake, "stdin-send")))
		}
	}
	if msg := c.fail(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"}); !strings.Contains(msg, "already") {
		t.Fatalf("twice: %q", msg)
	}
}

func TestUndoOverlappingAsksTheAgent(t *testing.T) {
	fake := setup(t)
	_, folder := gitRepo(t)
	c := startHost(t, 20*time.Millisecond)
	sendAndWork(t, c, folder, "aaaa1111", func() {
		writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title</h1>\n<p>Body</p>\n")
	})
	later := "<h1>Title!</h1>\n<p>Body</p>\n"
	writeFile(t, filepath.Join(folder, "index.html"), later) // a later edit on the same line

	r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
	if r["undone"] != false || r["asked"] != true {
		t.Fatalf("undo: %v", r)
	}
	if got := readText(t, filepath.Join(folder, "index.html")); got != later {
		t.Fatalf("files must not change: %q", got)
	}
	if argv := readText(t, filepath.Join(fake, "argv-send")); argv != "thread\nsend\nt-old\n-\n" {
		t.Fatalf("argv: %q", argv)
	}
	msg := readText(t, filepath.Join(fake, "stdin-send"))
	for _, want := range []string{"Undo your change for comment aaaa1111", "Benvenuti", "Shorter title",
		filepath.Join(folder, ".review", "outcomes", "aaaa1111.json"), `"status": "undone"`} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if s := storedComment(t, folder, "aaaa1111"); s["status"] != "done" {
		t.Fatalf("still done until the agent says so: %v", s)
	}
}

func TestUndoNonOverlappingLaterEdit(t *testing.T) {
	setup(t)
	_, folder := gitRepo(t)
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Old title</h1>\n\n\n\n\n\n<p>Body</p>\n")
	c := startHost(t, 20*time.Millisecond)
	sendAndWork(t, c, folder, "aaaa1111", func() {
		writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title</h1>\n\n\n\n\n\n<p>Body</p>\n")
	})
	writeFile(t, filepath.Join(folder, "index.html"), "<h1>Title</h1>\n\n\n\n\n\n<p>Body!</p>\n")
	if r := c.ok(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"}); r["undone"] != true {
		t.Fatalf("undo: %v", r)
	}
	if got := readText(t, filepath.Join(folder, "index.html")); got != "<h1>Old title</h1>\n\n\n\n\n\n<p>Body!</p>\n" {
		t.Fatalf("index.html: %q", got)
	}
}

func TestUndoErrors(t *testing.T) {
	setup(t)
	folder := t.TempDir()
	c := startHost(t, 20*time.Millisecond)
	if msg := c.fail(map[string]any{"type": "undo", "folder": folder, "comment": "zzzz9999"}); !strings.Contains(msg, "not") {
		t.Fatalf("unknown comment: %q", msg)
	}
	c.fail(map[string]any{"type": "undo", "folder": folder, "comment": "../x"})
	// sent to no thread (saved only): nobody to ask
	writeFile(t, filepath.Join(folder, ".review", "comments.json"), `[{"id": "aaaa1111", "text": "x", "status": "done"}]`)
	c.fail(map[string]any{"type": "undo", "folder": folder, "comment": "aaaa1111"})
}
