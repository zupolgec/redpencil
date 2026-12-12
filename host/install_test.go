package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestAllowsTheKnownExtensions(t *testing.T) {
	m, err := newManifest("/opt/redpencil/bin/redpencil", []string{"abcdefghijklmnopabcdefghijklmnop", extensionID})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"chrome-extension://" + extensionID + "/"}
	want = append(want, "chrome-extension://abcdefghijklmnopabcdefghijklmnop/")
	if strings.Join(m.AllowedOrigins, " ") != strings.Join(want, " ") {
		t.Fatalf("origins %v, want %v (no duplicates)", m.AllowedOrigins, want)
	}
	if m.Name != hostName || m.Type != "stdio" || m.Path != "/opt/redpencil/bin/redpencil" {
		t.Fatalf("manifest %+v", m)
	}
	if _, err := newManifest("/x", []string{"nope"}); err == nil {
		t.Fatal("a bad extension id must be refused")
	}
}

func TestManifestKeepsAWindowsPath(t *testing.T) {
	m, _ := newManifest(`C:\Users\me\AppData\Local\redpencil\bin\redpencil.exe`, nil)
	data, _ := json.Marshal(m)
	var back manifest
	if err := json.Unmarshal(data, &back); err != nil || back.Path != m.Path {
		t.Fatalf("path lost in JSON: %s", data)
	}
}

func TestBrowserDirsPerOS(t *testing.T) {
	home := filepath.Join("/home", "me")
	mac := browserDirs("darwin", home)
	linux := browserDirs("linux", home)
	for _, want := range []string{
		filepath.Join(home, "Library", "Application Support", "Google", "Chrome"),
		filepath.Join(home, "Library", "Application Support", "Microsoft Edge"),
		filepath.Join(home, "Library", "Application Support", "BraveSoftware", "Brave-Browser"),
		filepath.Join(home, "Library", "Application Support", "Chromium"),
	} {
		if !contains(mac, want) {
			t.Errorf("macOS: missing %s", want)
		}
	}
	for _, want := range []string{
		filepath.Join(home, ".config", "google-chrome"),
		filepath.Join(home, ".config", "chromium"),
		filepath.Join(home, ".config", "microsoft-edge"),
		filepath.Join(home, ".config", "BraveSoftware", "Brave-Browser"),
	} {
		if !contains(linux, want) {
			t.Errorf("Linux: missing %s", want)
		}
	}
}

func TestWindowsRegistryKeys(t *testing.T) {
	keys := windowsKeys()
	for _, want := range []string{
		`HKCU\Software\Google\Chrome\NativeMessagingHosts\dev.redpencil.host`,
		`HKCU\Software\Microsoft\Edge\NativeMessagingHosts\dev.redpencil.host`,
		`HKCU\Software\BraveSoftware\Brave-Browser\NativeMessagingHosts\dev.redpencil.host`,
		`HKCU\Software\Chromium\NativeMessagingHosts\dev.redpencil.host`,
	} {
		if !contains(keys, want) {
			t.Errorf("missing %s in %v", want, keys)
		}
	}
	if got := windowsManifestDir(filepath.Join("C:", "Users", "me", "AppData", "Local")); filepath.Base(got) != "redpencil" {
		t.Errorf("manifest folder %s", got)
	}
}

func TestHomebrewGetsTheStablePath(t *testing.T) {
	cellar := filepath.Join("/opt", "homebrew", "Cellar", "redpencil", "0.3.14", "bin", "redpencil")
	if got, want := homebrewOptPath(cellar), filepath.Join("/opt", "homebrew", "opt", "redpencil", "bin", "redpencil"); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if got := homebrewOptPath(filepath.Join("/home", "me", ".local", "bin", "redpencil")); got != "" {
		t.Fatalf("not Homebrew: got %s", got)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
