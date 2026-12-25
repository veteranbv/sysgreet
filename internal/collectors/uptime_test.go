package collectors

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/host"
)

// lxcfs gives a container its own /proc/uptime. The kernel's answer is about
// the machine below, which has been up for longer.
func TestUptimeInContainerIsItsOwn(t *testing.T) {
	if _, err := os.Stat(procUptime); runtime.GOOS == "linux" && err != nil {
		t.Fatal(err)
	}
	machine, err := host.UptimeWithContext(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func(path string) { procUptime = path }(procUptime)

	tests := map[string]time.Duration{
		"7.42 27.10\n": 7 * time.Second,
		"0.42 1.10\n":  0,
		// Without a usable file, the kernel's answer is better than none.
		"":            time.Duration(machine) * time.Second,
		"soon\n":      time.Duration(machine) * time.Second,
		"-7.42 1.0\n": time.Duration(machine) * time.Second,
	}
	for content, want := range tests {
		procUptime = filepath.Join(t.TempDir(), "uptime")
		if content != "" {
			if err := os.WriteFile(procUptime, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		info, err := NewSystemCollector().CollectSystem(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if info.Uptime < want || info.Uptime > want+time.Minute {
			t.Errorf("/proc/uptime is %q: want about %s, got %s", content, want, info.Uptime)
		}
	}
}
