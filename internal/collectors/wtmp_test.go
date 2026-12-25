package collectors

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"testing"
	"time"
)

func wtmpRecord(kind uint16, line, user, host string, at time.Time) []byte {
	return wtmpRecordFor(utmpCompat32, kind, line, user, host, at)
}

func wtmpRecordFor(layout utmpLayout, kind uint16, line, user, host string, at time.Time) []byte {
	rec := make([]byte, layout.size)
	binary.NativeEndian.PutUint16(rec[0:2], kind)
	copy(rec[8:40], line)
	copy(rec[44:76], user)
	copy(rec[76:332], host)
	if layout.sec64 {
		binary.NativeEndian.PutUint64(rec[layout.tvSec:], uint64(at.Unix())) //nolint:gosec // test fixture, timestamps fit
	} else {
		binary.NativeEndian.PutUint32(rec[layout.tvSec:], uint32(at.Unix())) //nolint:gosec // test fixture, timestamps fit
	}
	return rec
}

func TestScanWtmp_SkipsCurrentSession(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	yesterday := now.Add(-26 * time.Hour)
	var log bytes.Buffer
	log.Write(wtmpRecord(utmpUserProc, "pts/1", "alice", "198.51.100.4", yesterday))
	log.Write(wtmpRecord(8, "pts/1", "", "", yesterday.Add(time.Hour))) // logout
	log.Write(wtmpRecord(utmpUserProc, "pts/2", "bob", "203.0.113.7", now.Add(-time.Hour)))
	log.Write(wtmpRecord(utmpUserProc, "pts/3", "alice", "203.0.113.9", now)) // this session

	got, err := scanWtmp(bytes.NewReader(log.Bytes()), utmpCompat32, "alice", "pts/3", false)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Source != "198.51.100.4" || !got.Timestamp.Equal(yesterday) {
		t.Fatalf("want yesterday's login from 198.51.100.4, got %+v", got)
	}
}

func TestScanWtmp_ConsoleLoginUsesLine(t *testing.T) {
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	var log bytes.Buffer
	log.Write(wtmpRecord(utmpUserProc, "tty1", "alice", "", at))
	log.Write(wtmpRecord(utmpUserProc, "pts/0", "alice", "203.0.113.9", time.Now()))
	got, _ := scanWtmp(bytes.NewReader(log.Bytes()), utmpCompat32, "alice", "pts/0", false)
	if got == nil || got.Source != "tty1" {
		t.Fatalf("a console login has no host; want tty1, got %+v", got)
	}
}

func TestScanWtmp_FirstLoginEver(t *testing.T) {
	rec := wtmpRecord(utmpUserProc, "pts/0", "alice", "203.0.113.9", time.Now())
	for _, tty := range []string{"pts/0", "pts/7", ""} {
		got, _ := scanWtmp(bytes.NewReader(rec), utmpCompat32, "alice", tty, false)
		if got != nil {
			t.Fatalf("tty %q: only the current session exists; want nil, got %+v", tty, got)
		}
	}
}

func TestScanWtmp_BothLayouts(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	yesterday := now.Add(-26 * time.Hour)
	for name, layout := range map[string]utmpLayout{"compat32": utmpCompat32, "native64": utmpNative64} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			log.Write(wtmpRecordFor(layout, utmpUserProc, "pts/1", "alice", "198.51.100.4", yesterday))
			log.Write(wtmpRecordFor(layout, utmpUserProc, "pts/3", "alice", "203.0.113.9", now))
			got, err := scanWtmp(bytes.NewReader(log.Bytes()), layout, "alice", "pts/3", false)
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || !got.Timestamp.Equal(yesterday) || got.Source != "198.51.100.4" {
				t.Fatalf("want yesterday's login, got %+v", got)
			}
		})
	}
}

// A torn final write must not shift every record before it.
func TestScanWtmp_IgnoresPartialTrailingRecord(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	yesterday := now.Add(-26 * time.Hour)
	var log bytes.Buffer
	log.Write(wtmpRecord(utmpUserProc, "pts/1", "alice", "198.51.100.4", yesterday))
	log.Write(wtmpRecord(utmpUserProc, "pts/3", "alice", "203.0.113.9", now))
	log.Write(make([]byte, 100))
	got, _ := scanWtmp(bytes.NewReader(log.Bytes()), utmpCompat32, "alice", "pts/3", false)
	if got == nil || !got.Timestamp.Equal(yesterday) {
		t.Fatalf("want yesterday's login, got %+v", got)
	}
}

// Many tmux panes, new tabs and nested shells have no wtmp record of their own;
// the newest login is the current one and must not be reported.
func TestScanWtmp_ShellWithoutOwnRecord(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	yesterday := now.Add(-26 * time.Hour)
	var log bytes.Buffer
	log.Write(wtmpRecord(utmpUserProc, "pts/1", "alice", "198.51.100.4", yesterday))
	log.Write(wtmpRecord(utmpUserProc, "pts/0", "alice", "203.0.113.9", now.Add(-10*time.Second)))
	for _, tty := range []string{"pts/5", ""} {
		got, _ := scanWtmp(bytes.NewReader(log.Bytes()), utmpCompat32, "alice", tty, false)
		if got == nil || !got.Timestamp.Equal(yesterday) {
			t.Fatalf("tty %q: want yesterday's login, got %+v", tty, got)
		}
	}
}

// The current session is not always the newest record: a later login on
// another tty must not be reported as the previous one.
func TestScanWtmp_ReportsLoginBeforeCurrentSession(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	yesterday := now.Add(-26 * time.Hour)
	var log bytes.Buffer
	log.Write(wtmpRecord(utmpUserProc, "pts/1", "alice", "198.51.100.4", yesterday))
	log.Write(wtmpRecord(utmpUserProc, "pts/3", "alice", "203.0.113.9", now.Add(-time.Hour)))
	log.Write(wtmpRecord(utmpUserProc, "pts/4", "alice", "203.0.113.9", now))
	got, _ := scanWtmp(bytes.NewReader(log.Bytes()), utmpCompat32, "alice", "pts/3", false)
	if got == nil || !got.Timestamp.Equal(yesterday) {
		t.Fatalf("want yesterday's login, got %+v", got)
	}
}

type countingReader struct {
	*bytes.Reader
	n int
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.n += n
	return n, err
}

// wtmp can grow for months on a busy host. A login must read only its tail,
// starting at a record boundary.
func TestScanWtmp_LargeLog(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	yesterday := now.Add(-26 * time.Hour)
	var log bytes.Buffer
	for log.Len() < 2*wtmpTailBytes {
		log.Write(wtmpRecord(utmpUserProc, "pts/2", "bob", "203.0.113.7", yesterday))
	}
	log.Write(wtmpRecord(utmpUserProc, "pts/1", "alice", "198.51.100.4", yesterday))
	log.Write(wtmpRecord(utmpUserProc, "pts/3", "alice", "203.0.113.9", now))
	if (log.Len()-wtmpTailBytes)%utmpCompat32.size == 0 {
		t.Fatal("the tail must start inside a record for this test to mean anything")
	}

	r := &countingReader{Reader: bytes.NewReader(log.Bytes())}
	got, err := scanWtmp(r, utmpCompat32, "alice", "pts/3", false)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Source != "198.51.100.4" || !got.Timestamp.Equal(yesterday) {
		t.Fatalf("want yesterday's login from 198.51.100.4, got %+v", got)
	}
	if limit := wtmpTailBytes + utmpCompat32.size; r.n > limit {
		t.Fatalf("read %d of %d bytes, want at most %d", r.n, log.Len(), limit)
	}
}

func TestScanWtmp_32BitTimeAfter2038(t *testing.T) {
	previous := time.Date(2040, 1, 2, 3, 4, 5, 0, time.UTC)
	var log bytes.Buffer
	log.Write(wtmpRecord(utmpUserProc, "pts/1", "alice", "198.51.100.4", previous))
	log.Write(wtmpRecord(utmpUserProc, "pts/3", "alice", "203.0.113.9", previous.Add(time.Hour)))
	got, _ := scanWtmp(bytes.NewReader(log.Bytes()), utmpCompat32, "alice", "pts/3", false)
	if got == nil || !got.Timestamp.Equal(previous) {
		t.Fatalf("want %v, got %+v", previous, got)
	}
}

type loginEvent struct {
	kind             uint16
	line, user, host string
}

// TestScanWtmp_FindsTheCurrentSession covers terminals whose newest record
// is not the login that this shell belongs to. Records are oldest first.
func TestScanWtmp_FindsTheCurrentSession(t *testing.T) {
	const in, out, boot = utmpUserProc, utmpDeadProc, utmpBootTime
	alice := []loginEvent{
		{in, "pts/1", "alice", "last-month.example"},
		{out, "pts/1", "", ""},
		{in, "pts/0", "alice", "yesterday.example"},
		{out, "pts/0", "", ""},
		{in, "pts/0", "alice", "today.example"},
	}
	root := []loginEvent{
		{in, "pts/0", "root", "last-week.example"},
		{out, "pts/0", "", ""},
		{in, "pts/0", "root", "yesterday.example"},
		{out, "pts/0", "", ""},
		{in, "pts/3", "alice", "today.example"},
	}
	// tmux keeps running after its first login on pts/0 has ended.
	panes := []loginEvent{
		{in, "pts/0", "alice", "yesterday.example"},
		{in, "pts/1", "alice", "tmux(812).%0"},
		{out, "pts/0", "", ""},
		{in, "pts/4", "alice", "2001:db8::9"},
		{in, "pts/2", "alice", "tmux(812).%1"},
	}
	windows := func(hosts ...string) []loginEvent {
		log := []loginEvent{{in, "pts/0", "alice", "yesterday.example"}, {out, "pts/0", "", ""}, {in, "pts/0", "alice", "today.example"}}
		for i, host := range hosts {
			log = append(log, loginEvent{in, fmt.Sprintf("pts/%d", i+1), "alice", host})
		}
		return log
	}
	cases := []struct {
		name, user, tty, want string
		log                   []loginEvent
		switched              bool
	}{
		{"login after tmux panes were opened", "alice", "pts/4", "yesterday.example", panes, false},
		{"tmux pane with a record", "alice", "pts/2", "yesterday.example", panes, false},
		{"tmux pane of an earlier login", "alice", "pts/1", "yesterday.example", panes, false},
		{"root shell in someone else's tmux pane", "root", "pts/9", "last-week.example", append([]loginEvent{
			{in, "pts/7", "root", "last-week.example"},
			{out, "pts/7", "", ""},
			{in, "pts/8", "alice", "today.example"},
		}, loginEvent{in, "pts/9", "alice", "tmux(812).%1"}), false},
		{"tmux of a root shell that sudo opened", "root", "pts/9", "last-week.example", []loginEvent{
			{in, "pts/7", "root", "last-week.example"},
			{out, "pts/7", "", ""},
			{in, "pts/8", "alice", "today.example"},
			{in, "pts/9", "root", "tmux(812).%1"},
		}, true},
		{"mosh, which closes the SSH connection that started it", "alice", "pts/0", "yesterday.example", append(windows(), []loginEvent{
			{in, "pts/1", "alice", "mosh [812]"},
			{out, "pts/0", "", ""},
			{out, "pts/1", "", ""},
			{in, "pts/1", "alice", "2001:db8::9 via mosh [812]"},
		}...), false},
		{"screen and desktop terminals", "alice", "pts/9", "yesterday.example", windows(":pts/0:S.1", "today:S.2", ":0", ":0.0"), false},
		{"login from the host itself", "alice", "pts/5", "::1", []loginEvent{
			{in, "pts/3", "alice", "::1"},
			{in, "pts/5", "alice", "today.example"},
		}, false},
		{"login over a link-local address", "alice", "pts/5", "fe80::1%eth0", []loginEvent{
			{in, "pts/3", "alice", "fe80::1%eth0"},
			{in, "pts/5", "alice", "today.example"},
		}, false},
		{"graphical login", "alice", "pts/5", ":1", []loginEvent{
			{in, ":1", "alice", ":1"},
			{in, "pts/5", "alice", "today.example"},
		}, false},
		{"own record on the terminal", "alice", "pts/0", "yesterday.example", alice, false},
		{"new pane on an unused terminal", "alice", "pts/7", "yesterday.example", alice, false},
		{"new pane on a terminal used and closed before", "alice", "pts/1", "yesterday.example", alice, false},
		{"new pane on a terminal that a crash left open", "alice", "pts/1", "yesterday.example", []loginEvent{
			{in, "pts/1", "alice", "last-month.example"},
			{boot, "~", "reboot", "6.8.0"},
			{in, "pts/0", "alice", "yesterday.example"},
			{in, "pts/0", "alice", "today.example"},
		}, false},
		{"root shell on the terminal of someone else's login", "root", "pts/3", "yesterday.example", root, false},
		{"someone else's closed login on the terminal", "alice", "pts/2", "yesterday.example", append([]loginEvent{
			{in, "pts/2", "bob", "bob.example"},
			{out, "pts/2", "", ""},
		}, alice...), false},
		{"root logged in elsewhere after someone else's login", "root", "pts/3", "an-hour-ago.example", append(append([]loginEvent{}, root...),
			loginEvent{in, "pts/5", "root", "an-hour-ago.example"}), false},
		{"root shell on a terminal that sudo opened", "root", "pts/4", "yesterday.example", root, true},
		{"own record beats the login id", "alice", "pts/0", "yesterday.example", alice, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			for i, e := range tc.log {
				log.Write(wtmpRecord(e.kind, e.line, e.user, e.host, time.Unix(int64(1_000_000+i), 0)))
			}
			got, err := scanWtmp(bytes.NewReader(log.Bytes()), utmpCompat32, tc.user, tc.tty, tc.switched)
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || got.Source != tc.want {
				t.Fatalf("want the login from %s, got %+v", tc.want, got)
			}
		})
	}
}

func TestSwitchedUser(t *testing.T) {
	cases := []struct {
		loginuid string
		uid      int
		want     bool
	}{
		{"1000", 1000, false},
		{"1000", 0, true},
		{"0\n", 1000, true},
		{"0", 0, false},
		{"4294967295", 1000, false}, // no login started this process
		{"", 1000, false},           // no audit support
		{"-1", 1000, false},
		{"garbage", 1000, false},
	}
	for _, tc := range cases {
		if got := switchedUser(tc.loginuid, tc.uid); got != tc.want {
			t.Errorf("switchedUser(%q, %d) = %t, want %t", tc.loginuid, tc.uid, got, tc.want)
		}
	}
}
