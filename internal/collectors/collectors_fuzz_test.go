package collectors

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

func FuzzParseSSHEnv(f *testing.F) {
	seeds := []string{
		"",
		"   \t\n  ",
		"203.0.113.5 50000 192.0.2.10 22",
		"::ffff:203.0.113.9 50000 ::1 22",
		"2001:db8::5 50000 2001:db8::1 22",
		"fe80::1%eth0 50000 fe80::2%eth0 22",
		"::ffff:192.0.2.1%lo 1234",
		"not-an-ip 1234 5678",
		"  203.0.113.1\t50000  ",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, value string) {
		got := parseSSHEnv(value)

		if strings.TrimSpace(value) == "" {
			if got != "" {
				t.Fatalf("parseSSHEnv(%q) = %q, want empty", value, got)
			}
			return
		}
		if got == "" {
			t.Fatalf("parseSSHEnv(%q) returned empty for non-blank input", value)
		}
		if strings.ContainsFunc(got, unicode.IsSpace) {
			t.Fatalf("parseSSHEnv(%q) = %q contains whitespace", value, got)
		}
		if again := parseSSHEnv(got); again != got {
			t.Fatalf("parseSSHEnv is not idempotent: %q -> %q -> %q", value, got, again)
		}

		first := strings.Fields(value)[0]
		if _, err := netip.ParseAddr(first); err == nil {
			parsed, err := netip.ParseAddr(got)
			if err != nil {
				t.Fatalf("parseSSHEnv(%q) = %q failed netip.ParseAddr: %v", value, got, err)
			}
			if parsed.Zone() != "" {
				t.Fatalf("parseSSHEnv(%q) = %q kept IPv6 zone", value, got)
			}
			if parsed.Is4In6() {
				t.Fatalf("parseSSHEnv(%q) = %q left IPv4-mapped IPv6 unmapped", value, got)
			}
		}
	})
}

func FuzzPlatformAndOSRelease(f *testing.F) {
	f.Add([]byte("NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 24.04.4 LTS\"\n"), "ubuntu", "24.04")
	f.Add([]byte("# PRETTY_NAME=\"fake\"\nPRETTY_NAME='Debian GNU/Linux 12'\r\n"), "darwin", "15.1")
	f.Add([]byte("PRETTY_NAME=\"\"\n"), "rhel", "9.4")
	f.Add([]byte("ID=alpine\n"), "opensuse-leap", "15.6")
	f.Add([]byte(""), "über", "1.0")
	f.Add([]byte("PRETTY_NAME=Arch"), "Microsoft Windows 11 Pro", "10.0.26100")
	f.Add([]byte("\xff\xfePRETTY_NAME=\"test\""), "élan", "")

	f.Fuzz(func(t *testing.T, osRelease []byte, platform, version string) {
		if len(osRelease) > 2048 {
			osRelease = osRelease[:2048]
		}

		pretty := parseOSReleasePrettyName(osRelease)
		if strings.HasPrefix(pretty, "\"") || strings.HasSuffix(pretty, "\"") ||
			strings.HasPrefix(pretty, "'") || strings.HasSuffix(pretty, "'") {
			t.Fatalf("parseOSReleasePrettyName(%q) left outer quotes: %q", osRelease, pretty)
		}

		tc := titleCase(platform)
		if utf8.ValidString(platform) {
			if !utf8.ValidString(tc) {
				t.Fatalf("titleCase(%q) corrupted valid UTF-8 into %q", platform, tc)
			}
			if again := titleCase(tc); again != tc {
				t.Fatalf("titleCase is not idempotent on %q: %q -> %q", platform, tc, again)
			}
		}

		pp := prettyPlatform(platform, version)
		if utf8.ValidString(platform) && utf8.ValidString(version) && !utf8.ValidString(pp) {
			t.Fatalf("prettyPlatform(%q, %q) corrupted valid UTF-8 into %q", platform, version, pp)
		}
		if version != "" && !strings.Contains(pp, version) {
			t.Fatalf("prettyPlatform(%q, %q) = %q dropped version", platform, version, pp)
		}
	})
}

func FuzzScanWtmp(f *testing.F) {
	now := time.Unix(1700000000, 0)
	var valid32 bytes.Buffer
	valid32.Write(makeFuzzWtmpRecord(utmpCompat32, utmpUserProc, "pts/1", "alice", "198.51.100.4", now.Add(-time.Hour)))
	valid32.Write(makeFuzzWtmpRecord(utmpCompat32, utmpUserProc, "pts/2", "alice", "203.0.113.9", now))

	var valid64 bytes.Buffer
	valid64.Write(makeFuzzWtmpRecord(utmpNative64, utmpUserProc, "tty1", "bob", "", now.Add(-2*time.Hour)))
	valid64.Write(makeFuzzWtmpRecord(utmpNative64, utmpUserProc, "pts/0", "bob", "203.0.113.10", now))

	var blankUser32 bytes.Buffer
	blankUser32.Write(makeFuzzWtmpRecord(utmpCompat32, utmpUserProc, "pts/0", "", "host1", now.Add(-time.Hour)))
	blankUser32.Write(makeFuzzWtmpRecord(utmpCompat32, utmpUserProc, "pts/1", "", "host2", now))

	f.Add(valid32.Bytes(), "alice", "pts/2", false, false, []byte{1, 2, 3})
	f.Add(valid64.Bytes(), "bob", "pts/0", true, false, []byte{0, 0, 0, 0, 0})
	f.Add([]byte{}, "alice", "", false, true, []byte{9, 9})
	f.Add(make([]byte, 384), "", "pts/0", false, false, []byte{})
	f.Add(blankUser32.Bytes(), "", "pts/1", false, false, []byte{})

	f.Fuzz(func(t *testing.T, data []byte, username, tty string, native64, switched bool, tail []byte) {
		layout := utmpCompat32
		if native64 {
			layout = utmpNative64
		}
		// Cap size so fuzzing stays fast.
		maxBuf := layout.size * 16
		if len(data) > maxBuf {
			data = data[:maxBuf]
		}
		// Keep tail strictly shorter than one record to test torn-write invariance.
		if len(tail) >= layout.size {
			tail = tail[:layout.size-1]
		}
		aligned := data[:len(data)-len(data)%layout.size]

		got, err := scanWtmp(bytes.NewReader(aligned), layout, username, tty, switched)
		if err != nil {
			t.Fatalf("scanWtmp unexpected error: %v", err)
		}

		// Metamorphic invariant: appending a torn trailing partial record must not
		// change the parsed result.
		withTail := append(append([]byte{}, aligned...), tail...)
		gotTail, err := scanWtmp(bytes.NewReader(withTail), layout, username, tty, switched)
		if err != nil {
			t.Fatalf("scanWtmp(withTail) unexpected error: %v", err)
		}
		if !sameLastLogin(got, gotTail) {
			t.Fatalf("partial trailing record (%d bytes) changed scanWtmp result: %+v vs %+v", len(tail), got, gotTail)
		}

		if username == "" && got != nil {
			t.Fatalf("scanWtmp matched blank username: %+v", got)
		}

		if got != nil {
			if strings.ContainsRune(got.Source, 0) {
				t.Fatalf("scanWtmp Source contains NUL byte: %q", got.Source)
			}
			if strings.TrimSpace(got.Source) != got.Source {
				t.Fatalf("scanWtmp Source not trimmed: %q", got.Source)
			}
		}

		// Counting invariant: one USER_PROCESS record for username can only
		// be a previous login if someone else logged in to this session.
		matches := 0
		for off := 0; off+layout.size <= len(aligned); off += layout.size {
			rec := aligned[off : off+layout.size]
			if binary.NativeEndian.Uint16(rec[0:2]) == utmpUserProc && cString(rec[44:76]) == username {
				matches++
			}
		}
		need := 2
		if at := openRecord(aligned, layout, tty); at >= 0 && cString(aligned[at+44:at+76]) != username || at < 0 && switched {
			need = 1
		}
		if matches < need && got != nil {
			t.Fatalf("scanWtmp returned %+v with only %d matching records", got, matches)
		}
	})
}

func makeFuzzWtmpRecord(layout utmpLayout, kind uint16, line, user, host string, at time.Time) []byte {
	rec := make([]byte, layout.size)
	binary.NativeEndian.PutUint16(rec[0:2], kind)
	copy(rec[8:40], line)
	copy(rec[44:76], user)
	copy(rec[76:332], host)
	if layout.sec64 {
		binary.NativeEndian.PutUint64(rec[layout.tvSec:], uint64(at.Unix())) //nolint:gosec // fuzz seed timestamp
	} else {
		binary.NativeEndian.PutUint32(rec[layout.tvSec:], uint32(at.Unix())) //nolint:gosec // fuzz seed timestamp
	}
	return rec
}

func sameLastLogin(a, b *LastLoginInfo) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Source == b.Source && a.Timestamp.Equal(b.Timestamp)
}
