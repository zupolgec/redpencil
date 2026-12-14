package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"sync"
	"time"
)

var version = "0.3.15" // set by the release build: -ldflags "-X main.version=X.Y.Z"

// protocol is the version of the messages between the extension and this
// program; minProtocol is the oldest extension protocol it still serves. The
// extension compares them in hello and says which side to update.
const (
	protocol    = 1
	minProtocol = 1
)

// userError is a message the extension shows as it is.
type userError string

func (e userError) Error() string { return string(e) }

const genericError = "Something went wrong on this computer. Try again."

type request struct {
	ID       json.RawMessage `json:"id"`
	Type     string          `json:"type"`
	Origin   string          `json:"origin"`
	Folder   string          `json:"folder"`
	Folders  []string        `json:"folders"`
	Thread   *string         `json:"thread"`
	Comments []Comment       `json:"comments"`
	Lang     string          `json:"lang"`
	Comment  string          `json:"comment"` // undo: the comment's id
	IDs      []string        `json:"ids"`     // publish: the comments' ids
	Pending  []pending       `json:"pending"` // watch: comments the extension has with an agent

	// hello: what the extension speaks
	Protocol     int      `json:"protocol"`
	Version      string   `json:"version"`
	Capabilities []string `json:"capabilities"`
}

type host struct {
	log *log.Logger

	outMu sync.Mutex
	out   io.Writer

	storeMu sync.Mutex // comments.json and comments.md of every folder

	watchMu sync.Mutex
	watched []string
	every   time.Duration

	// outcomeMu keeps the outcomes of a comment in order: collecting, the
	// statuses sent again at watch and undo push one at a time
	outcomeMu sync.Mutex
	warned    map[string]bool // what the watch loop already logged, not to repeat it every tick
}

func newHost(out io.Writer, logger *log.Logger) *host {
	return &host{out: out, log: logger, every: time.Second, warned: map[string]bool{}}
}

// serve answers requests from in until it closes. Each request runs on its
// own goroutine, so a slow send does not hold up the others.
func (h *host) serve(in io.Reader) error {
	stop := make(chan struct{})
	defer close(stop)
	go h.watchLoop(stop)

	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		body, err := readMessage(in)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.handle(body)
		}()
	}
}

func (h *host) push(v any) error {
	h.outMu.Lock()
	defer h.outMu.Unlock()
	err := writeMessage(h.out, v)
	if err != nil {
		h.log.Printf("write: %v", err)
	}
	return err
}

func (h *host) handle(body []byte) {
	var req request
	if err := json.Unmarshal(body, &req); err != nil {
		h.log.Printf("bad request: %v", err)
		h.push(map[string]any{"re": nil, "ok": false, "error": "The request could not be read."})
		return
	}
	reply, err := h.dispatch(req)
	if err != nil {
		var ue userError
		if !errors.As(err, &ue) {
			h.log.Printf("%s: %v", req.Type, err)
			ue = genericError
		}
		h.push(map[string]any{"re": req.ID, "ok": false, "error": string(ue)})
		return
	}
	reply["re"] = req.ID
	reply["ok"] = true
	h.push(reply)
}

func (h *host) dispatch(req request) (map[string]any, error) {
	if req.Origin != "" {
		h.log.Printf("request %s for %s", req.Type, req.Origin)
	} else {
		h.log.Printf("request %s", req.Type)
	}
	switch req.Type {
	case "hello":
		h.log.Printf("extension %s, protocol %d", req.Version, req.Protocol)
		if req.Protocol < minProtocol {
			h.log.Printf("the extension is too old for this program (protocol %d, needs %d)", req.Protocol, minProtocol)
		}
		return map[string]any{"version": version, "protocol": protocol, "min": minProtocol,
			"t3": findT3() != "", "served": servedOrigins()}, nil
	case "suggest":
		folders := suggestFor(req.Origin)
		t3, err := t3Projects()
		if err != nil {
			h.log.Printf("%v", err)
		}
		return map[string]any{"folders": folders, "projects": projectChoices(folders, t3)}, nil
	case "site":
		return siteInfo(req.Origin), nil
	case "check":
		folder, err := checkFolder(req.Folder)
		if err != nil {
			return nil, err
		}
		return map[string]any{"folder": folder, "name": baseName(folder)}, nil
	case "threads":
		return h.threads(req)
	case "send":
		return h.send(req)
	case "watch":
		h.reconcile(h.watch(req.Folders), req.Pending)
		return map[string]any{}, nil
	case "undo":
		return h.undo(req)
	case "publish":
		return h.publish(req)
	}
	return nil, userError("This request is not supported by the installed redpencil.")
}
