package collectors

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/host"
)

// procUptime starts with the seconds since boot, as in "350735.47 234388.90".
// Only Linux has it. Tests replace it.
var procUptime = "/proc/uptime"

// uptimeSeconds prefers procUptime, as uptime(1) does. In an LXC container it
// is the uptime of the container, while the system call that gopsutil uses
// answers for the machine below.
func uptimeSeconds(ctx context.Context) (uint64, error) {
	if data, err := os.ReadFile(procUptime); err == nil {
		whole, _, _ := strings.Cut(string(data), ".")
		if seconds, err := strconv.ParseUint(whole, 10, 64); err == nil {
			return seconds, nil
		}
	}
	return host.UptimeWithContext(ctx)
}
