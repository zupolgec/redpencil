package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Box is an area on the page, in page pixels.
type Box struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Anchor is the element an area was drawn over, and the area as fractions of
// that element's box: the extension draws the area from it, so it follows the
// content when the layout moves.
type Anchor struct {
	Selector string  `json:"selector"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	W        float64 `json:"w"`
	H        float64 `json:"h"`
}

// Size is the viewport the comment was made in.
type Size struct {
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Comment is one comment, as the extension sends it.
type Comment struct {
	ID       string  `json:"id"`
	Origin   string  `json:"origin"`
	Page     string  `json:"page"`
	Title    string  `json:"title"`
	Quote    *string `json:"quote"`
	Element  *string `json:"element"`
	Selector *string `json:"selector"`
	Area     *Box    `json:"area"`
	Anchor   *Anchor `json:"anchor,omitempty"`
	Viewport *Size   `json:"viewport"`
	Text     string  `json:"text"`
	Created  string  `json:"created"`
	Status   string  `json:"status"`
	Reply    *string `json:"reply"`
	Thread   *string `json:"thread"`
	Shot     *string `json:"shot"`
	View     string  `json:"view,omitempty"` // "phone": made in the extension's phone view
	// set by the host from the agent's outcome: false when the change is done in
	// the folder but the site is served from elsewhere (waiting to be published)
	Live    *bool  `json:"live,omitempty"`
	Preview string `json:"preview,omitempty"` // .review/previews/<id>.png, how the change looks
}

// waitingToPublish is a change done in the folder of a site served from elsewhere.
func (c Comment) waitingToPublish() bool { return c.Status == "done" && c.Live != nil && !*c.Live }

// Ids end up in file names: only short lowercase letters and digits.
var validID = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

const pngPrefix = "data:image/png;base64,"

func reviewDir(folder string) string   { return filepath.Join(folder, ".review") }
func storePath(folder string) string   { return filepath.Join(reviewDir(folder), "comments.json") }
func outcomesDir(folder string) string { return filepath.Join(reviewDir(folder), "outcomes") }
func previewsDir(folder string) string { return filepath.Join(reviewDir(folder), "previews") }
func shotPath(id string) string        { return ".review/shots/" + id + ".png" }

// storageParts are the review storage of a folder, relative to it: what the
// host reads, writes, renames and removes.
var storageParts = []string{".review", ".review/comments.json", ".review/comments.md",
	".review/outcomes", ".review/shots", ".review/previews"}

// checkStorage refuses review storage that is a symbolic link, or goes
// through one: the host would write, rename or delete files outside the
// folder. Parts that don't exist yet are fine.
func checkStorage(folder string) error {
	for _, part := range storageParts {
		p := filepath.Join(folder, filepath.FromSlash(part))
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link: redpencil doesn't use review storage through links", p)
		}
	}
	return nil
}

// record is a stored comment. Kept as a map so fields this host does not know
// (older comments written by the Python server) survive a rewrite.
type record = map[string]any

func loadRecords(folder string) ([]record, error) {
	if err := checkStorage(folder); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(storePath(folder))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []record
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("comments.json: %w", err)
	}
	return items, nil
}

// saveRecords writes comments.json and comments.md, each all or nothing.
func saveRecords(folder string, items []record) error {
	if err := checkStorage(folder); err != nil {
		return err
	}
	if err := os.MkdirAll(reviewDir(folder), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(storePath(folder), data); err != nil {
		return err
	}
	md := markdown(folder, items)
	return writeAtomic(filepath.Join(reviewDir(folder), "comments.md"), []byte(md))
}

// mergeComments puts the incoming comments in the store: same id replaces,
// new ids go at the end.
func mergeComments(items []record, incoming []Comment) ([]record, error) {
	index := map[string]int{}
	for i, r := range items {
		if id, ok := r["id"].(string); ok {
			index[id] = i
		}
	}
	for _, c := range incoming {
		r, err := toRecord(c)
		if err != nil {
			return nil, err
		}
		if i, ok := index[c.ID]; ok {
			keepHostFields(items[i], r)
			items[i] = r
		} else {
			index[c.ID] = len(items)
			items = append(items, r)
		}
	}
	return items, nil
}

func toRecord(c Comment) (record, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var r record
	return r, json.Unmarshal(data, &r)
}

func toComment(r record) Comment {
	var c Comment
	if data, err := json.Marshal(r); err == nil {
		_ = json.Unmarshal(data, &c) // fields of another type stay empty
	}
	return c
}

// saveShot writes the screenshot of a comment (a png data URL) to
// .review/shots/<id>.png and points the comment at it.
func saveShot(folder string, c *Comment) error {
	if c.Shot == nil || !strings.HasPrefix(*c.Shot, "data:") {
		return nil // none, or already a path
	}
	if !strings.HasPrefix(*c.Shot, pngPrefix) {
		c.Shot = nil
		return nil
	}
	png, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(*c.Shot, pngPrefix))
	if err != nil {
		return fmt.Errorf("screenshot of %s: %w", c.ID, err)
	}
	dir := filepath.Join(reviewDir(folder), "shots")
	if err := checkStorage(folder); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := checkStorage(folder); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, c.ID+".png"), png); err != nil {
		return err
	}
	rel := shotPath(c.ID)
	c.Shot = &rel
	return nil
}

// writeAtomic replaces path with data all at once: a crash halfway never
// leaves a broken file.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func isClosed(status string) bool {
	return status == "done" || status == "answered" || status == "undone"
}

// markdown is comments.md: the same comments, for people and agents to read.
func markdown(folder string, items []record) string {
	open, waiting := 0, 0
	for _, r := range items {
		if s, _ := r["status"].(string); !isClosed(s) {
			open++
		}
		if toComment(r).waitingToPublish() {
			waiting++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Comments\n\nSource folder: `%s`. Open: %d.", folder, open)
	if waiting > 0 {
		fmt.Fprintf(&b, " Done and waiting to be published: %d.", waiting)
	}
	b.WriteString("\n\n")
	for i, r := range items {
		describe(&b, i+1, toComment(r))
	}
	return b.String()
}

func describe(b *strings.Builder, n int, c Comment) {
	status := c.Status
	if status == "" {
		status = "saved"
	}
	if c.waitingToPublish() {
		status = "done, waiting to be published"
	}
	fmt.Fprintf(b, "## %d. %s (%s)\n\n", n, orPage(c.Page), status)
	fmt.Fprintf(b, "- Id: %s\n", c.ID)
	if c.Origin != "" {
		fmt.Fprintf(b, "- Page: %s%s\n", c.Origin, c.Page)
	}
	if c.Title != "" {
		fmt.Fprintf(b, "- Title: %s\n", c.Title)
	}
	if s := deref(c.Quote); s != "" {
		fmt.Fprintf(b, "- Selected text: %q\n", s)
	}
	if s := deref(c.Element); s != "" {
		fmt.Fprintf(b, "- Element: %s\n", s)
	}
	if s := deref(c.Selector); s != "" {
		fmt.Fprintf(b, "- Selector: `%s`\n", s)
	}
	if a := c.Area; a != nil {
		fmt.Fprintf(b, "- Area: %.0f×%.0f px at %.0f, %.0f on the page\n", a.W, a.H, a.X, a.Y)
	}
	if v := c.Viewport; v != nil {
		fmt.Fprintf(b, "- Viewport: %.0f×%.0f px\n", v.W, v.H)
	}
	if c.View == "phone" {
		b.WriteString("- View: phone\n")
	}
	if s := deref(c.Shot); s != "" {
		fmt.Fprintf(b, "- Screenshot: %s\n", s)
	}
	if c.Preview != "" {
		fmt.Fprintf(b, "- Preview: %s\n", c.Preview)
	}
	if s := deref(c.Thread); s != "" {
		fmt.Fprintf(b, "- Thread: %s\n", s)
	}
	if c.Created != "" {
		fmt.Fprintf(b, "- Created: %s\n", c.Created)
	}
	fmt.Fprintf(b, "\n%s\n\n", c.Text)
	if s := deref(c.Reply); s != "" {
		fmt.Fprintf(b, "Reply: %s\n\n", s)
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func orPage(s string) string {
	if s == "" {
		return "page"
	}
	return s
}

// maxPreview caps the preview image an agent attaches to a change that is not
// live yet: it travels to the extension as a data URL, and Chrome takes at most
// 1 MB per message from this program.
const maxPreview = 700 << 10
