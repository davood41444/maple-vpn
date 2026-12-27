//go:build !windows

package dnsline

// systemServers: Android tells the engine about them with the network.
func systemServers() []string { return nil }
