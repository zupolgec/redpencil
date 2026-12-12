package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const (
	hostName = "dev.redpencil.host"
	// extensionID is the Chrome Web Store id; the unpacked extension has the
	// same one, because its manifest carries the store's public key.
	extensionID = "elhlpljlbcgghgoenabahnlpkmbiijlj"
)

var validExtensionID = regexp.MustCompile(`^[a-p]{32}$`)

type manifest struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	AllowedOrigins []string `json:"allowed_origins"`
}

// newManifest is the manifest for the binary bin, allowing the built-in
// extension ids and extra ones.
func newManifest(bin string, extra []string) (manifest, error) {
	var origins []string
	seen := map[string]bool{}
	for _, id := range append([]string{extensionID}, extra...) {
		if id == "" || seen[id] {
			continue
		}
		if !validExtensionID.MatchString(id) {
			return manifest{}, fmt.Errorf("%q is not an extension id (32 letters a to p)", id)
		}
		seen[id] = true
		origins = append(origins, "chrome-extension://"+id+"/")
	}
	return manifest{
		Name:           hostName,
		Description:    "redpencil: sends page comments to your coding agent",
		Path:           bin,
		Type:           "stdio",
		AllowedOrigins: origins,
	}, nil
}

// browserDirs are the profile folders of the Chrome-family browsers on
// macOS and Linux; a manifest goes in NativeMessagingHosts of each one there.
func browserDirs(goos, home string) []string {
	var base string
	var names []string
	if goos == "darwin" {
		base = filepath.Join(home, "Library", "Application Support")
		names = []string{
			"Google/Chrome", "Google/Chrome Beta", "Google/Chrome Dev", "Google/Chrome Canary",
			"Chromium",
			"BraveSoftware/Brave-Browser", "BraveSoftware/Brave-Browser-Beta", "BraveSoftware/Brave-Browser-Nightly",
			"Microsoft Edge", "Microsoft Edge Beta", "Microsoft Edge Dev", "Microsoft Edge Canary",
			"Vivaldi",
			"Arc/User Data",
		}
	} else {
		base = filepath.Join(home, ".config")
		names = []string{
			"google-chrome", "google-chrome-beta", "google-chrome-unstable",
			"chromium",
			"BraveSoftware/Brave-Browser", "BraveSoftware/Brave-Browser-Beta", "BraveSoftware/Brave-Browser-Nightly",
			"microsoft-edge", "microsoft-edge-beta", "microsoft-edge-dev",
			"vivaldi",
		}
	}
	dirs := make([]string, len(names))
	for i, n := range names {
		dirs[i] = filepath.Join(base, filepath.FromSlash(n))
	}
	return dirs
}

// windowsKeys are the registry keys (under HKCU) where Chrome, Edge, Brave
// and Chromium look for the manifest on Windows. Beta, Dev and Canary
// channels read the same key as their browser; Vivaldi reads Chrome's.
func windowsKeys() []string {
	keys := []string{}
	for _, vendor := range []string{`Google\Chrome`, `Microsoft\Edge`, `BraveSoftware\Brave-Browser`, `Chromium`} {
		keys = append(keys, `HKCU\Software\`+vendor+`\NativeMessagingHosts\`+hostName)
	}
	return keys
}

// windowsManifestDir is where the manifest file lives on Windows: the
// registry keys point at it.
func windowsManifestDir(localAppData string) string {
	return filepath.Join(localAppData, "redpencil")
}

// manifestDirs are the NativeMessagingHosts folders of the browsers present
// (on Windows, the one folder the registry points at).
func manifestDirs() []string {
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return []string{windowsManifestDir(d)}
		}
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var dirs []string
	for _, b := range browserDirs(runtime.GOOS, home) {
		if isDir(b) {
			dirs = append(dirs, filepath.Join(b, "NativeMessagingHosts"))
		}
	}
	return dirs
}

// runReg runs reg.exe (Windows only); tests replace it.
var runReg = func(args ...string) error {
	out, err := exec.Command("reg", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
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
	bin, err := binaryPath()
	if err != nil {
		return err
	}
	m, err := newManifest(bin, ids)
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(m, "", "  ")
	dirs := manifestDirs()
	if *dir != "" {
		dirs = []string{*dir}
	}
	if len(dirs) == 0 {
		return errors.New("no Chrome, Chromium, Brave, Edge or Vivaldi found for this user: open the browser once, or pass --dir <its NativeMessagingHosts folder>")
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
		if runtime.GOOS == "windows" && *dir == "" {
			for _, k := range windowsKeys() {
				if err := runReg("add", k, "/ve", "/t", "REG_SZ", "/d", p, "/f"); err != nil {
					return err
				}
				fmt.Fprintln(stdout, "Registered", k)
			}
		}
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
	if runtime.GOOS == "windows" && *dir == "" {
		for _, k := range windowsKeys() {
			if runReg("delete", k, "/f") == nil { // a missing key is fine
				fmt.Fprintln(stdout, "Unregistered", k)
			}
		}
	}
	return nil
}

// binaryPath is the absolute path of this program, links resolved. A
// Homebrew install gets its opt path instead, which stays the same across
// upgrades (the versioned Cellar folder is removed by brew cleanup).
func binaryPath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	p, err = filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if opt := homebrewOptPath(p); opt != "" && fileExists(opt) {
		return opt, nil
	}
	return p, nil
}

// homebrewOptPath maps <prefix>/Cellar/<name>/<version>/bin/<file> to
// <prefix>/opt/<name>/bin/<file>; "" for any other path.
func homebrewOptPath(p string) string {
	bin := filepath.Dir(p)
	versionDir := filepath.Dir(bin)
	nameDir := filepath.Dir(versionDir)
	cellar := filepath.Dir(nameDir)
	if filepath.Base(bin) != "bin" || filepath.Base(cellar) != "Cellar" {
		return ""
	}
	return filepath.Join(filepath.Dir(cellar), "opt", filepath.Base(nameDir), "bin", filepath.Base(p))
}
