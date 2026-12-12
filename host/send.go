package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// expandHome turns a leading ~ into the home folder.
func expandHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

// checkFolder returns the folder as an absolute path, if it is one.
func checkFolder(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", userError("Choose the folder with the source of the site.")
	}
	abs, err := filepath.Abs(expandHome(p))
	if err != nil {
		return "", userError("This folder does not exist.")
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", userError("This folder does not exist.")
	}
	if !info.IsDir() {
		return "", userError("This is a file, not a folder.")
	}
	return abs, nil
}

func baseName(folder string) string { return filepath.Base(folder) }

const badThread = "This thread can't be found in T3 Code. Choose another one."

func t3Missing() error {
	return userError("T3 Code is not installed on this computer.")
}

// t3Failed turns a t3 failure into a sentence for the user.
func (h *host) t3Failed(err error, what string) error {
	h.log.Printf("%v", err)
	if strings.Contains(err.Error(), "No T3 Code project") {
		return userError("This folder is not part of a T3 Code project. Add it in T3 Code first.")
	}
	return userError(what)
}

func (h *host) threads(req request) (map[string]any, error) {
	folder, err := checkFolder(req.Folder)
	if err != nil {
		return nil, err
	}
	bin := findT3()
	if bin == "" {
		return nil, t3Missing()
	}
	threads, err := listThreads(bin, folder)
	if err != nil {
		return nil, h.t3Failed(err, "Could not read the threads from T3 Code. Is it running?")
	}
	if len(threads) > 20 {
		threads = threads[:20]
	}
	return map[string]any{"threads": threads}, nil
}

func (h *host) send(req request) (map[string]any, error) {
	folder, err := checkFolder(req.Folder)
	if err != nil {
		return nil, err
	}
	if len(req.Comments) == 0 {
		return nil, userError("There are no comments to send.")
	}
	for i := range req.Comments {
		if !validID.MatchString(req.Comments[i].ID) {
			return nil, userError("A comment could not be read. Reload the page and try again.")
		}
	}
	if req.Thread != nil && *req.Thread != "" && !validThread(*req.Thread) {
		return nil, userError(badThread)
	}
	if err := h.store(folder, req.Comments); err != nil {
		h.log.Printf("save in %s: %v", folder, err)
		return nil, userError("Could not save the comments in the folder of the site.")
	}
	h.snapshotSent(folder, req.Comments)

	bin := findT3()
	if bin == "" {
		return nil, userError("T3 Code is not installed on this computer: the comments are saved in the folder.")
	}
	message := agentMessage(folder, req.Origin, req.Comments) + ownerInstructions(folder, req.Origin)
	var thread Thread
	if req.Thread == nil || *req.Thread == "" {
		title := threadTitle(req.Origin, req.Comments)
		thread, err = startThread(bin, folder, title, message)
	} else {
		thread = Thread{ID: *req.Thread}
		err = sendToThread(bin, thread.ID, message)
	}
	if err != nil {
		return nil, h.t3Failed(err, "Could not send the comments to T3 Code. Is it running?")
	}
	if thread.Link == "" {
		thread.Link = threadLink(bin, folder, thread.ID)
	}
	if err := h.markSent(folder, req.Comments, thread.ID); err != nil {
		h.log.Printf("mark sent in %s: %v", folder, err)
	}
	h.log.Printf("sent %d comments from %s to thread %s", len(req.Comments), folder, thread.ID)
	reply := map[string]any{"id": thread.ID}
	if thread.Link != "" {
		reply["link"] = thread.Link
	}
	return map[string]any{"thread": reply}, nil
}

// store saves the screenshots and merges the comments into comments.json.
func (h *host) store(folder string, comments []Comment) error {
	for i := range comments {
		if err := saveShot(folder, &comments[i]); err != nil {
			return err
		}
	}
	h.storeMu.Lock()
	defer h.storeMu.Unlock()
	items, err := loadRecords(folder)
	if err != nil {
		return err
	}
	if items, err = mergeComments(items, comments); err != nil {
		return err
	}
	return saveRecords(folder, items)
}

// markSent records the thread. A comment the agent already picked up keeps
// the status the agent gave it.
func (h *host) markSent(folder string, comments []Comment, thread string) error {
	ids := map[string]bool{}
	for _, c := range comments {
		ids[c.ID] = true
	}
	h.storeMu.Lock()
	defer h.storeMu.Unlock()
	items, err := loadRecords(folder)
	if err != nil {
		return err
	}
	for _, r := range items {
		id, _ := r["id"].(string)
		if !ids[id] {
			continue
		}
		r["thread"] = thread
		if s, _ := r["status"].(string); s == "" || s == "saved" {
			r["status"] = "sent"
		}
	}
	if err := saveRecords(folder, items); err != nil {
		return fmt.Errorf("save: %w", err)
	}
	return nil
}
