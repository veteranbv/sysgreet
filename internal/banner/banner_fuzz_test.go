package banner

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/veteranbv/sysgreet/internal/ascii"
	"github.com/veteranbv/sysgreet/internal/collectors"
	"github.com/veteranbv/sysgreet/internal/config"
	"github.com/veteranbv/sysgreet/internal/terminal"
)

func FuzzBannerFormattingAndBuild(f *testing.F) {
	renderer, err := ascii.NewRenderer()
	if err != nil {
		f.Fatalf("NewRenderer() error = %v", err)
	}

	f.Add(int64(4*24*time.Hour+12*time.Hour), int64(26*time.Hour), uint64(3700000000), uint64(16000000000), 0.45, 8, "pve1.home.lan", "Ubuntu 24.04", "24.04", "amd64", 80)
	f.Add(int64(0), int64(-time.Minute), uint64(0), uint64(0), math.NaN(), 0, "", "", "", "", 0)
	f.Add(int64(-time.Second), int64(30*time.Second), uint64(math.MaxUint64), uint64(math.MaxUint64), math.Inf(1), 4, "日本語", "macOS", "15.1", "arm64", 20)
	f.Add(int64(math.MaxInt64), int64(10*24*time.Hour), uint64(200), uint64(100), -1.0, -2, "host-01", "Debian 12", "12.7", "amd64", 40)
	f.Add(int64(30*time.Second), int64(5*time.Minute), uint64(50), uint64(100), 95.0, 1, "\033[31mhost", "Linux", "", "amd64", 15)

	f.Fuzz(func(t *testing.T, uptimeNanos, agoNanos int64, used, total uint64, loadVal float64, cores int, hostname, osName, osVer, arch string, width int) {
		if len(hostname) > 96 {
			hostname = hostname[:96]
		}
		if len(osName) > 64 {
			osName = osName[:64]
		}
		if len(osVer) > 32 {
			osVer = osVer[:32]
		}
		if len(arch) > 32 {
			arch = arch[:32]
		}
		if width > 200 {
			width = width%200 + 1
		}
		if width < -4 {
			width = -(width % 4)
		}

		// humanDuration invariants.
		d := time.Duration(uptimeNanos)
		hd := humanDuration(d)
		if d <= 0 {
			if hd != "unknown" {
				t.Fatalf("humanDuration(%v) = %q, want unknown", d, hd)
			}
		} else {
			if hd == "" || hd == "unknown" {
				t.Fatalf("humanDuration(%v) = %q", d, hd)
			}
			fields := strings.Fields(hd)
			if len(fields) == 0 || len(fields) > 2 {
				t.Fatalf("humanDuration(%v) = %q has %d segments, want 1..2", d, hd, len(fields))
			}
			for _, seg := range fields {
				if seg == "0d" || seg == "0h" {
					t.Fatalf("humanDuration(%v) = %q emitted zero major unit %q", d, hd, seg)
				}
			}
		}

		// relativeTime invariants.
		now := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
		rt := relativeTime(now.Add(-time.Duration(agoNanos)), now)
		if rt == "" {
			t.Fatalf("relativeTime returned empty string")
		}
		if strings.Contains(rt, "-") {
			t.Fatalf("relativeTime(%v ago) emitted negative duration %q", time.Duration(agoNanos), rt)
		}

		// bytePair and percent invariants.
		bp := bytePair(used, total)
		if !strings.Contains(bp, "/") || strings.Contains(bp, "NaN") || strings.Contains(bp, "Inf") {
			t.Fatalf("bytePair(%d, %d) = %q invalid", used, total, bp)
		}
		pct := percent(used, total)
		if total == 0 && pct != 0 {
			t.Fatalf("percent(%d, 0) = %d, want 0", used, pct)
		}
		if total > 0 && used <= total && (pct < 0 || pct > 100) {
			t.Fatalf("percent(%d, %d) = %d outside [0, 100]", used, total, pct)
		}

		// levelFor monotonicity and thresholds.
		lvl := levelFor(loadVal)
		if !math.IsNaN(loadVal) {
			switch {
			case loadVal >= 0.90 && lvl != LevelCrit:
				t.Fatalf("levelFor(%v) = %v, want LevelCrit", loadVal, lvl)
			case loadVal >= 0.75 && loadVal < 0.90 && lvl != LevelWarn:
				t.Fatalf("levelFor(%v) = %v, want LevelWarn", loadVal, lvl)
			case loadVal < 0.75 && lvl != LevelNormal:
				t.Fatalf("levelFor(%v) = %v, want LevelNormal", loadVal, lvl)
			}
		}

		// Full BuildWithSnapshot invariants.
		cfg := config.Default()
		b, err := New(collectors.Providers{}, renderer, BuildersForConfig(cfg))
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		mode := "load"
		if cores%2 != 0 {
			mode = "usage"
		}
		snap := collectors.Snapshot{
			System: collectors.SystemInfo{
				Hostname:    hostname,
				OS:          osName,
				OSVersion:   osVer,
				Arch:        arch,
				Uptime:      d,
				CurrentUser: "demo",
				Datetime:    now,
			},
			Resources: collectors.ResourceInfo{
				Memory: collectors.MemoryInfo{Total: total, Available: used},
				Disk:   collectors.DiskInfo{Path: "/", Total: total, Used: used},
				CPU: collectors.CPUInfo{
					Load1:  loadVal,
					Load5:  loadVal,
					Load15: loadVal,
					Usage:  loadVal,
					Cores:  cores,
					Mode:   mode,
				},
			},
			LastLogin: &collectors.LastLoginInfo{
				Timestamp: now.Add(-time.Duration(agoNanos)),
				Source:    "192.0.2.10",
			},
		}

		out := b.BuildWithSnapshot(snap, cfg, terminal.Env{Width: width, Profile: terminal.ProfileNoColor})
		if out.Header.Hostname == "" {
			t.Fatalf("BuildWithSnapshot produced empty Header.Hostname")
		}
		if width > 0 && out.Header.Art != "" {
			for _, line := range strings.Split(out.Header.Art, "\n") {
				if w := terminal.DisplayWidth(line); w > width {
					t.Fatalf("Header.Art exceeds width %d (%d cols): %q", width, w, line)
				}
			}
		}

		// Any emitted meter must be finite so downstream renderers and JSON never fail.
		for _, sec := range out.Sections {
			for _, it := range sec.Items {
				if it.Meter != nil && (math.IsNaN(*it.Meter) || math.IsInf(*it.Meter, 0)) {
					t.Fatalf("section %q item %q emitted non-finite meter: %v", sec.Key, it.Label, *it.Meter)
				}
			}
		}
	})
}
