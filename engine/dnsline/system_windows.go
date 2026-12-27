package dnsline

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// systemServers lists the DNS servers of the adapters that lead to the internet. Our own adapter has no gateway.
func systemServers() (list []string) {
	size := uint32(16 << 10)
	for range 3 {
		buf := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET, windows.GAA_FLAG_INCLUDE_GATEWAYS|windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return nil
		}
		for a := first; a != nil; a = a.Next {
			if a.OperStatus != windows.IfOperStatusUp || a.FirstGatewayAddress == nil {
				continue
			}
			for s := a.FirstDnsServerAddress; s != nil; s = s.Next {
				if ip := s.Address.IP(); ip != nil {
					list = append(list, ip.String())
				}
			}
		}
		return list
	}
	return nil
}
