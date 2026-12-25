package network

import (
	"net"
	"reflect"
	"slices"
	"strings"
	"testing"

	gnet "github.com/shirou/gopsutil/v4/net"
)

func FuzzSelectAddresses(f *testing.F) {
	f.Add("eth0|up|192.0.2.10/24,fe80::1/64;wg0|up|10.8.0.2/24;docker0|up|172.17.0.1/16;lo|up,loopback|127.0.0.1/8", "10.8.0.2", 3)
	f.Add("enp3s0|up|198.51.100.5/24;ppp0|up|100.64.0.9/32;eth1||203.0.113.1/24", "", 2)
	f.Add("eth0|up|0.0.0.0/8,224.0.0.1/4,203.0.113.5/24;eth1|up|0.0.0.0/32", "", 3)
	f.Add("eth0|up|fe80::1/64,2001:db8::42/64;em0|up|192.0.2.5/24", "", 1)
	f.Add("eth0|up|not-an-ip,::/128,ff02::1/16,::1/128", "bad-route", 0)
	f.Add("eth0|up|192.0.2.1/24;eth1|up|192.0.2.2/24;eth2|up|192.0.2.3/24", "192.0.2.1", -1)
	f.Add("eth0|up|192.0.2.1/24;eth0|up|192.0.2.2/24", "", 3)

	f.Fuzz(func(t *testing.T, spec, routeRaw string, maxAdditional int) {
		if len(spec) > 1024 {
			spec = spec[:1024]
		}
		stats := parseFuzzStats(spec)
		routeIP := addrIP(routeRaw)

		primary, additional, err := selectAddresses(stats, routeIP, maxAdditional)
		if err != nil {
			t.Fatalf("selectAddresses unexpected error: %v", err)
		}

		// Determinism invariant.
		primary2, additional2, err2 := selectAddresses(stats, routeIP, maxAdditional)
		if err2 != nil || !reflect.DeepEqual(primary, primary2) || !reflect.DeepEqual(additional, additional2) {
			t.Fatalf("selectAddresses is not deterministic")
		}

		// Limit bound invariant.
		if maxAdditional > 0 && len(additional) > maxAdditional {
			t.Fatalf("len(additional) = %d > maxAdditional %d", len(additional), maxAdditional)
		}

		// Primary interface must not also appear in additional.
		if primary != nil {
			for _, a := range additional {
				if a.Interface == primary.Interface {
					t.Fatalf("primary interface %q repeated in additional: %+v", primary.Interface, additional)
				}
			}
		}

		// Every additional entry must come from a distinct, non-virtual, non-loopback,
		// usable unicast IP, sorted in non-decreasing rank order.
		seenAdditional := make(map[string]struct{}, len(additional))
		for i, a := range additional {
			if _, dup := seenAdditional[a.Interface]; dup {
				t.Fatalf("additional[%d] repeats interface %q: %+v", i, a.Interface, additional)
			}
			seenAdditional[a.Interface] = struct{}{}
			ip := net.ParseIP(a.IP)
			if ip == nil {
				t.Fatalf("additional[%d] has unparseable IP %q", i, a.IP)
			}
			if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
				t.Fatalf("additional[%d] has unusable IP %q on %q", i, a.IP, a.Interface)
			}
			if ip.To4() == nil && !ip.IsGlobalUnicast() {
				t.Fatalf("additional[%d] has non-global IPv6 %q on %q", i, a.IP, a.Interface)
			}
			if isVirtual(gnet.InterfaceStat{Name: a.Interface}) {
				t.Fatalf("additional[%d] includes virtual interface %q", i, a.Interface)
			}
			if !slices.ContainsFunc(stats, func(s gnet.InterfaceStat) bool { return s.Name == a.Interface && !isLoopback(s) }) {
				t.Fatalf("additional[%d] includes loopback interface %q", i, a.Interface)
			}
			if i > 0 && rankInterface(additional[i-1].Interface) > rankInterface(a.Interface) {
				t.Fatalf("additional out of rank order: %q (%d) before %q (%d)",
					additional[i-1].Interface, rankInterface(additional[i-1].Interface),
					a.Interface, rankInterface(a.Interface))
			}
		}

		// Default route precedence: if any interface carries routeIP, it wins primary.
		if routeIP != nil && hasRouteMatch(stats, routeIP) {
			if primary == nil {
				t.Fatalf("routeIP %v present in stats but primary is nil", routeIP)
			}
			gotIP := net.ParseIP(primary.IP)
			if gotIP == nil || !gotIP.Equal(routeIP) {
				t.Fatalf("primary IP %q does not match routeIP %v", primary.IP, routeIP)
			}
		}

		// Without route match, primary (when present) must also satisfy usable IP constraints.
		if primary != nil && (routeIP == nil || !hasRouteMatch(stats, routeIP)) {
			ip := net.ParseIP(primary.IP)
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
				t.Fatalf("non-route primary has unusable IP %q on %q", primary.IP, primary.Interface)
			}
		}
	})
}

func parseFuzzStats(spec string) []gnet.InterfaceStat {
	if spec == "" {
		return nil
	}
	entries := strings.Split(spec, ";")
	if len(entries) > 16 {
		entries = entries[:16]
	}
	stats := make([]gnet.InterfaceStat, 0, len(entries))
	byName := make(map[string]int, len(entries))
	for _, entry := range entries {
		parts := strings.SplitN(entry, "|", 3)
		if len(parts) < 3 {
			continue
		}
		name := parts[0]
		idx, exists := byName[name]
		if !exists {
			idx = len(stats)
			byName[name] = idx
			stats = append(stats, gnet.InterfaceStat{Name: name})
		}
		if parts[1] != "" {
			stats[idx].Flags = append(stats[idx].Flags, strings.Split(parts[1], ",")...)
		}
		if parts[2] != "" {
			for _, raw := range strings.Split(parts[2], ",") {
				stats[idx].Addrs = append(stats[idx].Addrs, gnet.InterfaceAddr{Addr: raw})
			}
		}
	}
	return stats
}

func hasRouteMatch(stats []gnet.InterfaceStat, routeIP net.IP) bool {
	for _, s := range stats {
		for _, a := range s.Addrs {
			if ip := addrIP(a.Addr); ip != nil && ip.Equal(routeIP) {
				return true
			}
		}
	}
	return false
}
