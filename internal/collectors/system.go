package collectors

import (
	"context"
	"os"
	"time"
)

// gatherTimeout bounds total collection time. A login banner that is a few
// metrics short beats one that hangs the shell.
const gatherTimeout = 250 * time.Millisecond

// SystemInfo captures host identity and session metadata.
type SystemInfo struct {
	Hostname    string
	OS          string
	OSVersion   string
	Arch        string
	Uptime      time.Duration
	CurrentUser string
	HomeDir     string
	IsRoot      bool
	Datetime    time.Time
}

// Address represents an IP address bound to an interface.
type Address struct {
	IP        string
	Interface string
}

// NetworkInfo summarizes primary and secondary addresses.
type NetworkInfo struct {
	Primary    *Address
	Additional []Address
}

// SessionInfo provides connection-specific metadata.
type SessionInfo struct {
	RemoteAddr string
	Source     string
}

// MemoryInfo captures memory usage snapshot.
type MemoryInfo struct {
	Total     uint64
	Available uint64
}

// DiskInfo captures disk usage the way df reports it. Total is the space
// usable by ordinary users (Used + Available); blocks reserved for root are
// excluded so the percentage matches df.
type DiskInfo struct {
	Path  string
	Total uint64
	Used  uint64
}

// CPUInfo captures load or usage metrics.
type CPUInfo struct {
	Load1  float64
	Load5  float64
	Load15 float64
	Usage  float64
	Cores  int
	Mode   string // "load" or "usage"
}

// ResourceInfo bundles resource metrics for display.
type ResourceInfo struct {
	Memory MemoryInfo
	Disk   DiskInfo
	CPU    CPUInfo
}

// LastLoginInfo contains last successful login data.
type LastLoginInfo struct {
	Timestamp time.Time
	Source    string
}

// Snapshot aggregates all collector outputs for banner rendering.
type Snapshot struct {
	System    SystemInfo
	Network   NetworkInfo
	Session   SessionInfo
	Resources ResourceInfo
	LastLogin *LastLoginInfo
}

// SystemCollector defines host identity collection behavior.
type SystemCollector interface {
	CollectSystem(ctx context.Context) (SystemInfo, error)
}

// NetworkCollector defines network snapshot behavior.
type NetworkCollector interface {
	CollectNetwork(ctx context.Context) (NetworkInfo, error)
}

// ResourceCollector defines resource metrics behavior.
type ResourceCollector interface {
	CollectResources(ctx context.Context) (ResourceInfo, error)
}

// SessionCollector defines remote session detection behavior.
type SessionCollector interface {
	CollectSession(ctx context.Context) (SessionInfo, error)
}

// LastLoginCollector defines retrieval of last-login metadata.
type LastLoginCollector interface {
	CollectLastLogin(ctx context.Context) (*LastLoginInfo, error)
}

// Providers groups all collectors used to build a snapshot.
type Providers struct {
	System    SystemCollector
	Network   NetworkCollector
	Resources ResourceCollector
	Session   SessionCollector
	LastLogin LastLoginCollector
}

type apply func(*Snapshot)

// Gather builds a Snapshot using the configured providers. Collectors run
// concurrently and share a single deadline; whatever has finished by then is
// used and the rest is abandoned, so a stuck collector can never delay a
// login even if it ignores context cancellation. Missing collectors and
// failures are tolerated to allow graceful degradation.
func (p Providers) Gather(ctx context.Context) Snapshot {
	ctx, cancel := context.WithTimeout(ctx, gatherTimeout)
	defer cancel()

	jobs := p.jobs(ctx)
	results := make(chan apply, len(jobs))
	for _, job := range jobs {
		go func() { results <- job() }()
	}

	var snap Snapshot
	// The banner is built around the host name. Reading it is a single cheap
	// call, so it must not be lost when the full system probe fails or misses
	// the deadline.
	snap.System.Hostname, _ = os.Hostname()
	for range jobs {
		select {
		case fn := <-results:
			if fn != nil {
				fn(&snap)
			}
		case <-ctx.Done():
			recordError("gather", ctx.Err())
			return snap
		}
	}
	return snap
}

func (p Providers) jobs(ctx context.Context) []func() apply {
	var jobs []func() apply
	if c := p.System; c != nil {
		jobs = append(jobs, report("system", func() (apply, error) {
			sys, err := c.CollectSystem(ctx)
			return func(s *Snapshot) { s.System = sys }, err
		}))
	}
	if c := p.Network; c != nil {
		jobs = append(jobs, report("network", func() (apply, error) {
			netInfo, err := c.CollectNetwork(ctx)
			return func(s *Snapshot) { s.Network = netInfo }, err
		}))
	}
	if c := p.Resources; c != nil {
		jobs = append(jobs, report("resources", func() (apply, error) {
			res, err := c.CollectResources(ctx)
			return func(s *Snapshot) { s.Resources = res }, err
		}))
	}
	if c := p.Session; c != nil {
		jobs = append(jobs, report("session", func() (apply, error) {
			session, err := c.CollectSession(ctx)
			return func(s *Snapshot) { s.Session = session }, err
		}))
	}
	if c := p.LastLogin; c != nil {
		jobs = append(jobs, report("last_login", func() (apply, error) {
			last, err := c.CollectLastLogin(ctx)
			return func(s *Snapshot) { s.LastLogin = last }, err
		}))
	}
	return jobs
}

func report(name string, collect func() (apply, error)) func() apply {
	return func() apply {
		fn, err := collect()
		if err != nil {
			recordError(name, err)
			return nil
		}
		return fn
	}
}

// DemoSnapshot returns a realistic demo snapshot for screenshots and testing.
func DemoSnapshot() Snapshot {
	now := time.Now()
	return Snapshot{
		System: SystemInfo{
			Hostname:    "sysgreet",
			OS:          "Ubuntu 24.04.4 LTS",
			OSVersion:   "24.04",
			Arch:        "amd64",
			Uptime:      4*24*time.Hour + 12*time.Hour + 33*time.Minute,
			CurrentUser: "demo",
			HomeDir:     "/home/demo",
			Datetime:    now,
		},
		Network: NetworkInfo{
			Primary: &Address{
				IP:        "192.168.1.42",
				Interface: "eth0",
			},
			Additional: []Address{
				{IP: "100.101.42.7", Interface: "tailscale0"},
			},
		},
		Session: SessionInfo{
			RemoteAddr: "192.168.1.20",
			Source:     "ssh",
		},
		Resources: ResourceInfo{
			Memory: MemoryInfo{
				Total:     16 * 1024 * 1024 * 1024,           // 16 GiB
				Available: 12*1024*1024*1024 + 300*1024*1024, // 12.3 GiB
			},
			Disk: DiskInfo{
				Path:  "/",
				Total: 476 * 1024 * 1024 * 1024,
				Used:  412 * 1024 * 1024 * 1024, // past the warning threshold
			},
			CPU: CPUInfo{
				Load1:  0.45,
				Load5:  0.52,
				Load15: 0.60,
				Cores:  8,
				Mode:   "load",
			},
		},
		LastLogin: &LastLoginInfo{
			Timestamp: now.Add(-26 * time.Hour),
			Source:    "192.168.1.20",
		},
	}
}
