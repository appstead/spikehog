//go:build !linux

package dhcpd

import (
	"fmt"
	"syscall"
)

// prepareSocket lets the socket send broadcasts and share its port. spikehog serves DHCP on Linux only;
// this keeps the package building and testable elsewhere.
func prepareSocket(fd uintptr, _ string) error {
	s := int(fd)

	if err := syscall.SetsockoptInt(s, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1); err != nil {
		return fmt.Errorf("SO_REUSEADDR: %w", err)
	}
	if err := syscall.SetsockoptInt(s, syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1); err != nil {
		return fmt.Errorf("SO_BROADCAST: %w", err)
	}

	return nil
}

// RaiseNetBindService has nothing to raise outside Linux.
func RaiseNetBindService() (bool, error) { return false, nil }
