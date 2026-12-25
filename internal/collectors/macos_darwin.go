package collectors

import "syscall"

// macOSVersion returns a version such as "15.1", as sw_vers does.
func macOSVersion() string {
	version, err := syscall.Sysctl("kern.osproductversion")
	recordError("macOS version", err)
	return version
}
