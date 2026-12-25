package collectors

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestResourceCollectorReturnsMetrics(t *testing.T) {
	collector := NewResourceCollector()
	info, err := collector.CollectResources(context.Background())
	if err != nil {
		t.Fatalf("CollectResources error: %v", err)
	}
	if info.Memory.Total == 0 {
		t.Fatalf("expected memory total > 0")
	}
	if info.Memory.Available == 0 {
		t.Fatalf("expected memory available > 0")
	}
	if info.Disk.Total == 0 {
		t.Fatalf("expected disk total > 0")
	}
	if info.Disk.Used == 0 {
		t.Fatalf("expected disk used > 0")
	}
	if info.CPU.Mode == "" {
		t.Fatalf("expected CPU mode set")
	}
}

func TestSystemCollectorDoesNotNeedHelperPrograms(t *testing.T) {
	// A job started by cron or launchd can have a short PATH. On a loaded
	// machine a helper program can also be too slow.
	t.Setenv("PATH", t.TempDir())
	info, err := NewSystemCollector().CollectSystem(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	if info.Hostname != hostname || info.OS == "" || info.Uptime <= 0 || info.CurrentUser == "" {
		t.Fatalf("facts are missing: %+v", info)
	}
	// Some Linux distributions, such as Arch, have no version.
	if runtime.GOOS == "darwin" && !strings.ContainsAny(info.OS, "0123456789") {
		t.Fatalf("macOS has no version: %q", info.OS)
	}
}

func TestOSReleaseNamesTheOS(t *testing.T) {
	defer func(path string) { osReleasePath = path }(osReleasePath)
	osReleasePath = filepath.Join(t.TempDir(), "os-release")
	otherName, otherVersion := osVersion(t.Context()) // without the file

	tests := []struct{ content, name, version string }{
		{"NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04.4 LTS\"\n", "Ubuntu 24.04.4 LTS", "24.04"},
		{"PRETTY_NAME=\"NixOS 25.11 (Xantusia)\"\n", "NixOS 25.11 (Xantusia)", ""},
		{"PRETTY_NAME=\"Kali GNU/Linux Rolling\"\nVERSION_ID=\"2026.4\"\n", "Kali GNU/Linux Rolling", "2026.4"},
		// Neither names a version, so another source must.
		{"PRETTY_NAME=\"Manjaro Linux\"\nBUILD_ID=rolling\n", "Manjaro Linux", otherVersion},
		{"VERSION_ID=9\n", otherName, otherVersion},
	}
	for _, tt := range tests {
		if err := os.WriteFile(osReleasePath, []byte(tt.content), 0o600); err != nil {
			t.Fatal(err)
		}
		name, version := osVersion(t.Context())
		if name != tt.name || version != tt.version {
			t.Errorf("%q: got %q, %q, want %q, %q", tt.content, name, version, tt.name, tt.version)
		}
	}
}

// The gather tests run on synctest's virtual clock: the stubs' sleeps and
// Gather's deadline are exact, so the bounds below cannot flake on a slow
// runner.

func TestGatherRunsCollectorsConcurrently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Each stub sleeps 30ms; serial execution would take 150ms.
		start := time.Now()
		providers := Providers{
			System:    slowSystemCollector{},
			Network:   slowNetworkCollector{},
			Resources: slowResourceCollector{},
			Session:   slowSessionCollector{},
			LastLogin: slowLastLoginCollector{},
		}
		snap := providers.Gather(context.Background())

		if elapsed := time.Since(start); elapsed != 30*time.Millisecond {
			t.Errorf("Gather took %v; concurrent collectors should finish together at 30ms", elapsed)
		}
		if snap.System.Hostname != "slow" {
			t.Errorf("system snapshot missing, got %+v", snap.System)
		}
		if snap.Network.Primary == nil {
			t.Error("network snapshot missing")
		}
		if snap.Session.RemoteAddr != "203.0.113.7" {
			t.Errorf("session snapshot missing, got %+v", snap.Session)
		}
		if snap.LastLogin == nil {
			t.Error("last login snapshot missing")
		}
	})
}

func TestGatherAllStragglersDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Every collector blocks past the deadline. Each one must still be
		// able to deliver after Gather returns. A result buffer smaller
		// than the number of collectors leaves a goroutine blocked, and
		// synctest fails the bubble.
		start := time.Now()
		snap := (Providers{
			System:    hanger{},
			Network:   hanger{},
			Resources: hanger{},
			Session:   hanger{},
			LastLogin: hanger{},
		}).Gather(context.Background())
		if elapsed := time.Since(start); elapsed != gatherTimeout {
			t.Errorf("Gather took %v; want exactly the %v deadline", elapsed, gatherTimeout)
		}
		if snap.System.Hostname == "late" || snap.Network.Primary != nil || snap.Session.RemoteAddr != "" || snap.LastLogin != nil {
			t.Errorf("stragglers applied after the deadline: %+v", snap)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
	})
}

type hanger struct{}

func (hanger) CollectSystem(context.Context) (SystemInfo, error) {
	time.Sleep(10 * time.Second)
	return SystemInfo{Hostname: "late"}, nil
}

func (hanger) CollectNetwork(context.Context) (NetworkInfo, error) {
	time.Sleep(10 * time.Second)
	return NetworkInfo{Primary: &Address{IP: "10.0.0.1"}}, nil
}

func (hanger) CollectResources(context.Context) (ResourceInfo, error) {
	time.Sleep(10 * time.Second)
	return ResourceInfo{}, nil
}

func (hanger) CollectSession(context.Context) (SessionInfo, error) {
	time.Sleep(10 * time.Second)
	return SessionInfo{RemoteAddr: "203.0.113.9"}, nil
}

func (hanger) CollectLastLogin(context.Context) (*LastLoginInfo, error) {
	time.Sleep(10 * time.Second)
	return &LastLoginInfo{}, nil
}

func TestGatherToleratesHangingCollector(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// One collector blocks without honoring ctx; the others finish.
		// Gather must return exactly at the deadline with the finished
		// results applied.
		providers := Providers{
			System:  hangingSystemCollector{},
			Session: slowSessionCollector{},
		}
		start := time.Now()
		snap := providers.Gather(context.Background())
		if elapsed := time.Since(start); elapsed != gatherTimeout {
			t.Errorf("Gather took %v; want exactly the %v deadline", elapsed, gatherTimeout)
		}
		if snap.Session.RemoteAddr != "203.0.113.7" {
			t.Errorf("results from finished collectors should survive a timeout, got %+v", snap.Session)
		}

		// Let the abandoned collector finish. synctest fails the test if
		// its goroutine is still blocked when the bubble ends, so this
		// proves a straggler drains into Gather's buffered channel instead
		// of leaking.
		time.Sleep(time.Minute)
		synctest.Wait()
	})
}

// The banner is built around the host name, so it must not depend on the rest
// of the system probe finishing in time or at all.
func TestGatherKeepsHostnameWithoutSystemProbe(t *testing.T) {
	want, err := os.Hostname()
	if err != nil || want == "" {
		t.Fatalf("no host name to compare with: %q, %v", want, err)
	}
	for name, collector := range map[string]SystemCollector{
		"probe misses the deadline": hangingSystemCollector{},
		"probe fails":               failingSystemCollector{},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				snap := Providers{System: collector}.Gather(context.Background())
				if snap.System.Hostname != want {
					t.Errorf("Hostname = %q, want %q", snap.System.Hostname, want)
				}
				time.Sleep(time.Minute)
				synctest.Wait()
			})
		})
	}
}

type failingSystemCollector struct{}

func (failingSystemCollector) CollectSystem(context.Context) (SystemInfo, error) {
	return SystemInfo{}, errors.New("probe failed")
}

type slowSystemCollector struct{}

func (slowSystemCollector) CollectSystem(ctx context.Context) (SystemInfo, error) {
	time.Sleep(30 * time.Millisecond)
	return SystemInfo{Hostname: "slow"}, nil
}

type slowNetworkCollector struct{}

func (slowNetworkCollector) CollectNetwork(ctx context.Context) (NetworkInfo, error) {
	time.Sleep(30 * time.Millisecond)
	return NetworkInfo{Primary: &Address{IP: "10.0.0.1", Interface: "eth0"}}, nil
}

type slowResourceCollector struct{}

func (slowResourceCollector) CollectResources(ctx context.Context) (ResourceInfo, error) {
	time.Sleep(30 * time.Millisecond)
	return ResourceInfo{}, nil
}

type slowSessionCollector struct{}

func (slowSessionCollector) CollectSession(ctx context.Context) (SessionInfo, error) {
	time.Sleep(30 * time.Millisecond)
	return SessionInfo{RemoteAddr: "203.0.113.7"}, nil
}

type slowLastLoginCollector struct{}

func (slowLastLoginCollector) CollectLastLogin(ctx context.Context) (*LastLoginInfo, error) {
	time.Sleep(30 * time.Millisecond)
	return &LastLoginInfo{Timestamp: time.Now()}, nil
}

// hangingSystemCollector ignores context cancellation entirely, modeling a
// blocking syscall; Gather must still return at its deadline.
type hangingSystemCollector struct{}

func (hangingSystemCollector) CollectSystem(ctx context.Context) (SystemInfo, error) {
	time.Sleep(10 * time.Second)
	return SystemInfo{}, nil
}

func TestParseSSHEnv(t *testing.T) {
	tests := map[string]string{
		"203.0.113.5 50000 192.0.2.10 22":    "203.0.113.5",
		"::ffff:203.0.113.9 50000 ::1 22":    "203.0.113.9",
		"2001:db8::5 50000 2001:db8::1 22":   "2001:db8::5",
		"fe80::1%eth0 50000 fe80::2%eth0 22": "fe80::1",
		"":                                   "",
	}
	for in, want := range tests {
		if got := parseSSHEnv(in); got != want {
			t.Errorf("parseSSHEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrettyPlatform(t *testing.T) {
	tests := []struct{ platform, version, want string }{
		{"darwin", "15.0", "macOS 15.0"},
		{"rhel", "9.4", "RHEL 9.4"},
		{"opensuse-leap", "15.6", "openSUSE 15.6"},
		{"Microsoft Windows 11 Pro", "10.0.26100", "Microsoft Windows 11 Pro 10.0.26100"},
	}
	for _, tt := range tests {
		if got := prettyPlatform(tt.platform, tt.version); got != tt.want {
			t.Errorf("prettyPlatform(%q, %q) = %q, want %q", tt.platform, tt.version, got, tt.want)
		}
	}
}
