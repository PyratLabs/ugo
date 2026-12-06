//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Ctrl-C signals the whole foreground process group. Tools like terraform
// catch it and shut down slowly, so ugo must wait for them, not exit first.
func TestInterruptWaitsForCommand(t *testing.T) {
	if signal.Ignored(os.Interrupt) {
		t.Skip("SIGINT is ignored here, so the command cannot trap it")
	}
	bin := buildUgo(t)

	t.Run("command traps Ctrl-C", func(t *testing.T) {
		dir, code := interrupt(t, bin, "trap 'sleep 1; echo > done; exit 3' INT; echo > ready; sleep 30")
		if _, err := os.Stat(filepath.Join(dir, "done")); err != nil {
			t.Error("ugo exited before its command finished handling Ctrl-C")
		}
		if code != 3 {
			t.Errorf("exit code = %d, want the command's exit code 3", code)
		}
	})

	t.Run("command killed by Ctrl-C", func(t *testing.T) {
		if _, code := interrupt(t, bin, "echo > ready; sleep 30"); code != 130 {
			t.Errorf("exit code = %d, want 130 (128 + SIGINT, as shells report)", code)
		}
	})
}

// interrupt runs script as a verb in its own process group, sends SIGINT to
// the group once the script writes "ready", and returns the verb's directory
// and ugo's exit code.
func interrupt(t *testing.T, bin, script string) (string, int) {
	t.Helper()
	dir := t.TempDir()
	cfg := "commands:\n  slow:\n    cmd: " + script + "\n"
	if err := os.WriteFile(filepath.Join(dir, "ugo.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "--trust", "slow")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "HOME="+t.TempDir())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			t.Fatal("command never started")
		}
	}

	syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
	var exitErr *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exitErr) {
		t.Fatalf("ugo exit = %v, want a non-zero exit code", err)
	}
	return dir, exitErr.ExitCode()
}
