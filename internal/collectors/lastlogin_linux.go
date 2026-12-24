package collectors

import (
	"os"
	"runtime"
	"strings"
)

const wtmpPath = "/var/log/wtmp"

func hostUtmpLayout() utmpLayout {
	if runtime.GOARCH == "arm64" {
		return utmpNative64
	}
	return utmpCompat32
}

func previousLogin(username, tty string) (*LastLoginInfo, error) {
	f, err := os.Open(wtmpPath)
	if err != nil {
		// Missing history (containers, distributions that moved to
		// wtmpdb) is normal; omit the line.
		return nil, nil
	}
	defer f.Close()
	// Unreadable on kernels without audit support; the terminal decides.
	loginuid, _ := os.ReadFile("/proc/self/loginuid")
	return scanWtmp(f, hostUtmpLayout(), username, tty, switchedUser(string(loginuid), os.Getuid()))
}

// currentTTY names the session's terminal the way wtmp records it
// ("pts/3"): sshd's SSH_TTY when set, otherwise the terminal on stdin.
func currentTTY() string {
	target := os.Getenv("SSH_TTY")
	if target == "" {
		var err error
		if target, err = os.Readlink("/proc/self/fd/0"); err != nil {
			return ""
		}
	}
	tty, ok := strings.CutPrefix(target, "/dev/")
	if !ok {
		return ""
	}
	return tty
}
