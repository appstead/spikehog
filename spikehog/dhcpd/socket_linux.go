package dhcpd

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// prepareSocket lets the socket send broadcasts and share its port with a DHCP client of the host, and
// binds it to the interface where the kernel allows that without a privilege (5.7 and later).
func prepareSocket(fd uintptr, iface string) error {
	s := int(fd)

	if err := unix.SetsockoptInt(s, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		return fmt.Errorf("SO_REUSEADDR: %w", err)
	}
	if err := unix.SetsockoptInt(s, unix.SOL_SOCKET, unix.SO_BROADCAST, 1); err != nil {
		return fmt.Errorf("SO_BROADCAST: %w", err)
	}

	err := unix.SetsockoptString(s, unix.SOL_SOCKET, unix.SO_BINDTODEVICE, iface)
	if err != nil && !errors.Is(err, unix.EPERM) {
		return fmt.Errorf("SO_BINDTODEVICE %s: %w", iface, err)
	}

	return nil
}

// RaiseNetBindService makes CAP_NET_BIND_SERVICE effective on every thread when it is only permitted: the
// image gives the binary the capability as permitted only (setcap +p), so the program still starts in a
// container that dropped it. Blocky's util.RaiseNetBindService does the same, but its package pulls in logrus.
func RaiseNetBindService() (bool, error) {
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}

	var data [2]unix.CapUserData
	if err := unix.Capget(&hdr, &data[0]); err != nil {
		return false, err
	}

	const bit = uint32(1) << unix.CAP_NET_BIND_SERVICE // capability 10: the first word

	switch {
	case data[0].Permitted&bit == 0:
		return false, nil
	case data[0].Effective&bit != 0:
		return true, nil
	}

	data[0].Effective |= bit

	// all threads, since bind may run on any of them; AllThreadsSyscall needs CGO_ENABLED=0, as the image has
	_, _, errno := syscall.AllThreadsSyscall(unix.SYS_CAPSET,
		uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(&data[0])), 0)
	if errno != 0 {
		return false, errno
	}

	return true, nil
}
