package collectors

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	utmpBootTime  = 2 // BOOT_TIME
	utmpUserProc  = 7 // USER_PROCESS
	utmpDeadProc  = 8 // DEAD_PROCESS
	wtmpTailBytes = 1 << 20
)

// utmpLayout describes glibc's struct utmp. The leading fields are the same
// everywhere; the session and timestamp after ut_exit are not.
type utmpLayout struct {
	size  int
	tvSec int  // offset of ut_tv.tv_sec
	sec64 bool // tv_sec is 64 bits wide
}

var (
	// Most targets, 32- and 64-bit alike: glibc keeps int32 session and
	// timestamp fields so 32-bit and 64-bit programs share the file.
	utmpCompat32 = utmpLayout{size: 384, tvSec: 340}
	// aarch64 never had a 32-bit glibc ABI to share with, so it uses a
	// long ut_session and a native 64-bit struct timeval.
	utmpNative64 = utmpLayout{size: 400, tvSec: 344, sec64: true}
)

// scanWtmp returns the login by username that preceded the current session.
// The current session is the login that is open on tty. If that login belongs
// to someone else, or switched says that username did not log in here
// (sudo -i), the newest login is the answer. Any other shell with no open
// login on its terminal (a tmux pane, a new terminal tab) belongs to the
// user's newest login. Some terminal programs write a record for each window;
// that is not a login.
func scanWtmp(r io.ReadSeeker, layout utmpLayout, username, tty string, switched bool) (*LastLoginInfo, error) {
	if username == "" || layout.size <= 0 {
		return nil, nil
	}
	buf, err := readWtmpTail(r, layout)
	if err != nil {
		return nil, err
	}
	end := len(buf)
	switch at := openRecord(buf, layout, tty); {
	case at >= 0 && cString(buf[at+44:at+76]) != username:
	case at >= 0 && !isWindow(buf[at:]):
		end = at
	case !switched:
		end = max(0, newestLogin(buf, layout, username))
	}
	at := newestLogin(buf[:end], layout, username)
	if at < 0 {
		return nil, nil
	}
	return loginFrom(buf[at:at+layout.size], layout), nil
}

// switchedUser reports whether uid belongs to someone other than the user who
// logged in. loginuid is the content of /proc/self/loginuid, which sudo and su
// leave alone. It is 4294967295 for a process that no login started.
func switchedUser(loginuid string, uid int) bool {
	id, err := strconv.ParseUint(strings.TrimSpace(loginuid), 10, 32)
	return err == nil && id != math.MaxUint32 && id != uint64(uid) //nolint:gosec // uids are not negative on Linux
}

// readWtmpTail reads the newest whole records.
func readWtmpTail(r io.ReadSeeker, layout utmpLayout) ([]byte, error) {
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	recSize := int64(layout.size)
	start := max(0, size-wtmpTailBytes)
	start -= start % recSize
	buf := make([]byte, size-start)
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	// A torn final write leaves a partial record; walking back from it
	// would misread every record before it.
	return buf[:len(buf)-len(buf)%layout.size], nil
}

// openRecord returns the offset of the login or window that is still open on
// tty, or -1. A logout on tty closes it, and a reboot closes all of them.
func openRecord(buf []byte, layout utmpLayout, tty string) int {
	if tty == "" {
		return -1
	}
	for off := len(buf) - layout.size; off >= 0; off -= layout.size {
		kind := binary.NativeEndian.Uint16(buf[off:])
		if kind == utmpBootTime {
			return -1
		}
		if cString(buf[off+8:off+40]) != tty {
			continue
		}
		switch kind {
		case utmpUserProc:
			return off
		case utmpDeadProc:
			return -1
		}
	}
	return -1
}

// newestLogin returns the offset of the newest login by username, or -1.
func newestLogin(buf []byte, layout utmpLayout, username string) int {
	for off := len(buf) - layout.size; off >= 0; off -= layout.size {
		if binary.NativeEndian.Uint16(buf[off:]) == utmpUserProc && cString(buf[off+44:off+76]) == username && !isWindow(buf[off:]) {
			return off
		}
	}
	return -1
}

// isWindow tells the window of a terminal program from a login. tmux, screen,
// mosh and some desktop terminals add a record for each terminal they open,
// with something in the host field that is neither a name nor an address:
// "tmux(812).%3", ":pts/0:S.1", "203.0.113.9 via mosh [812]" or ":0".
func isWindow(rec []byte) bool {
	if !strings.HasPrefix(cString(rec[8:40]), "pts/") {
		// A graphical login has the host ":0" too, but on ":0" or "tty2".
		return false
	}
	host := cString(rec[76:332])
	_, err := netip.ParseAddr(host)
	return err != nil && strings.ContainsAny(host, ":( ")
}

func loginFrom(rec []byte, layout utmpLayout) *LastLoginInfo {
	var sec int64
	if layout.sec64 {
		sec = int64(binary.NativeEndian.Uint64(rec[layout.tvSec:])) //nolint:gosec // wtmp timestamps are far below 2^63
	} else {
		// Reading the 32-bit field unsigned keeps timestamps valid
		// past 2038.
		sec = int64(binary.NativeEndian.Uint32(rec[layout.tvSec:]))
	}
	source := cString(rec[76:332])
	if source == "" {
		source = cString(rec[8:40])
	}
	return &LastLoginInfo{Timestamp: time.Unix(sec, 0), Source: source}
}

func cString(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}
