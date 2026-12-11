package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

const (
	hostName    = "dev.redpencil.host"
	extensionID = "jjkpgmebjohjfikolakhcnopbmioamgh"
)

var validExtensionID = regexp.MustCompile(`^[a-p]{32}$`)

type manifest struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	AllowedOrigins []string `json:"allowed_origins"`
}

// browserDirs are the profile folders of the Chrome-family browsers.
func browserDirs(home string) []string {
	if runtime.GOOS == "darwin" {
		base := filepath.Join(home, "Library", "Application Support")
		return []string{
			filepath.Join(base, "Google", "Chrome"),
			filepath.Join(base, "Google", "Chrome Beta"),
			filepath.Join(base, "Google", "Chrome Canary"),
			filepath.Join(base, "Chromium"),
			filepath.Join(base, "BraveSoftware", "Brave-Browser"),
			filepath.Join(base, "Microsoft Edge"),
		}
	}
	base := filepath.Join(home, ".config")
	return []string{
		filepath.Join(base, "google-chrome"),
		filepath.Join(base, "google-chrome-beta"),
		filepath.Join(base, "google-chrome-unstable"),
		filepath.Join(base, "chromium"),
		filepath.Join(base, "BraveSoftware", "Brave-Browser"),
		filepath.Join(base, "microsoft-edge"),
	}
}

// manifestDirs are the NativeMessagingHosts folders of the browsers present.
func manifestDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var dirs []string
	for _, b := range browserDirs(home) {
		if isDir(b) {
			dirs = append(dirs, filepath.Join(b, "NativeMessagingHosts"))
		}
	}
	return dirs
}

type stringList []string

func (s *stringList) String() string     { return fmt.Sprint(*s) }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func install(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	var ids stringList
	fs.Var(&ids, "extension-id", "also allow this extension id (repeatable)")
	dir := fs.String("dir", "", "write the manifest only in this folder")
	if err := fs.Parse(args); err != nil {
		return err
	}
	origins := []string{"chrome-extension://" + extensionID + "/"}
	for _, id := range ids {
		if !validExtensionID.MatchString(id) {
			return fmt.Errorf("%q is not an extension id (32 letters a to p)", id)
		}
		if id != extensionID {
			origins = append(origins, "chrome-extension://"+id+"/")
		}
	}
	bin, err := binaryPath()
	if err != nil {
		return err
	}
	m := manifest{
		Name:           hostName,
		Description:    "redpencil: sends page comments to your coding agent",
		Path:           bin,
		Type:           "stdio",
		AllowedOrigins: origins,
	}
	data, _ := json.MarshalIndent(m, "", "  ")
	dirs := manifestDirs()
	if *dir != "" {
		dirs = []string{*dir}
	}
	if len(dirs) == 0 {
		return errors.New("no Chrome, Chromium, Brave or Edge found for this user")
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
		p := filepath.Join(d, hostName+".json")
		if err := writeAtomic(p, append(data, '\n')); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Installed", p)
	}
	return nil
}

func uninstall(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	dir := fs.String("dir", "", "remove the manifest only from this folder")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dirs := manifestDirs()
	if *dir != "" {
		dirs = []string{*dir}
	}
	for _, d := range dirs {
		p := filepath.Join(d, hostName+".json")
		if err := os.Remove(p); err == nil {
			fmt.Fprintln(stdout, "Removed", p)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// binaryPath is the absolute path of this program, links resolved.
func binaryPath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return filepath.Abs(p)
}
