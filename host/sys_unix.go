//go:build !windows

package main

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

// lockFile takes an exclusive lock on f, waiting for it.
func lockFile(f *os.File) error   { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }
func unlockFile(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }

// detach makes cmd outlive this process and its terminal.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// terminate asks a process to stop.
func terminate(pid int) { syscall.Kill(pid, syscall.SIGTERM) }

// alive tells whether a process is still running.
func alive(pid int) bool { return pid > 0 && syscall.Kill(pid, 0) == nil }

// openNoFollow opens f for reading, refusing a symbolic link.
func openNoFollow(f string) (*os.File, error) {
	return os.OpenFile(f, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
}

// stopSignals are the signals that stop a review server.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM}

func browserCommand(url string) *exec.Cmd {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", url)
	}
	return exec.Command("xdg-open", url)
}

// executable is p if it is a file this user can run.
func executable(p string) (string, bool) {
	info, err := os.Stat(p)
	return p, err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}
