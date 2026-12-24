//go:build unix

package bootstrap_test

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// OpenSSH gives a command pipes, but other SSH servers may use a socket.
func TestNonInteractiveSSHSessionOnSocketIsSilent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping policy integration in short mode")
	}

	bin := buildBinary(t)
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	client, server := os.NewFile(uintptr(fds[0]), "client"), os.NewFile(uintptr(fds[1]), "server")
	defer client.Close()

	cmd := exec.Command(bin)
	cmd.Env = append(cleanEnv(t.TempDir()), "SSH_CONNECTION=203.0.113.5 50000 192.0.2.10 22")
	cmd.Stdin, cmd.Stdout = server, server
	err = cmd.Start()
	_ = server.Close() // the child has its own copy; reading ends when it exits
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(client)
	if err := cmd.Wait(); err != nil || len(got) != 0 {
		t.Fatalf("expected silence, got err=%v stdout=%q", err, got)
	}
}

// When the new config cannot be written, the old one must stay in use.
func TestFailedOverwriteKeepsConfig(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping policy integration in short mode")
	}

	bin := buildBinary(t)
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".sysgreet.yaml")
	const custom = "ascii:\n  font: standard\n"
	if err := os.WriteFile(cfgPath, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}

	// A file size limit of zero fails the write the way a full disk does.
	cmd := exec.Command("sh", "-c", `ulimit -f 0; exec "$0" --init-config --config-policy overwrite`, bin)
	cmd.Env = cleanEnv(home)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("expected the overwrite to fail, got: %s", out)
	}

	if got, err := os.ReadFile(cfgPath); err != nil || string(got) != custom {
		t.Errorf("config is not in place: err=%v content=%q", err, got)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 1 {
		t.Errorf("want only the config, got %v", entries)
	}
}
