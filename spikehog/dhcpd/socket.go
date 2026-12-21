package dhcpd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/net/ipv4"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
)

// packetConn is a UDP socket that tells which interface a datagram came in on and sends out of one
// interface. Tests replace it.
type packetConn interface {
	ReadFrom(b []byte) (n, ifIndex int, src netip.AddrPort, err error)
	WriteTo(b []byte, to netip.AddrPort) error
	SetReadDeadline(t time.Time) error
	Close() error
}

// maxPacket fits any DHCP message on an Ethernet network.
const maxPacket = 1500

// udpConn listens on every address, so it receives broadcasts, and pins its traffic to one interface with
// IP_PKTINFO, which needs no privilege (SO_BINDTODEVICE, tried too, does on older kernels).
type udpConn struct {
	pc      *ipv4.PacketConn
	ifIndex int
	src     net.IP
}

// listenUDP opens port on iface; src is the address replies come from.
func listenUDP(ctx context.Context, iface *net.Interface, src netip.Addr, port int) (packetConn, error) {
	lc := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		var serr error

		err := raw.Control(func(fd uintptr) { serr = prepareSocket(fd, iface.Name) })

		return errors.Join(err, serr)
	}}

	c, err := lc.ListenPacket(ctx, "udp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}

	pc := ipv4.NewPacketConn(c)
	if err := pc.SetControlMessage(ipv4.FlagInterface, true); err != nil {
		c.Close()

		return nil, fmt.Errorf("ask for the interface of each packet: %w", err)
	}

	var from net.IP
	if src.IsValid() {
		from = ip4(src)
	}

	return &udpConn{pc: pc, ifIndex: iface.Index, src: from}, nil
}

func (c *udpConn) ReadFrom(b []byte) (int, int, netip.AddrPort, error) {
	n, cm, src, err := c.pc.ReadFrom(b)
	if err != nil {
		return 0, 0, netip.AddrPort{}, err
	}

	ifIndex := c.ifIndex // a system that does not say is trusted to have bound the socket to the device
	if cm != nil {
		ifIndex = cm.IfIndex
	}

	var from netip.AddrPort
	if u, ok := src.(*net.UDPAddr); ok {
		from = u.AddrPort()
	}

	return n, ifIndex, from, nil
}

func (c *udpConn) WriteTo(b []byte, to netip.AddrPort) error {
	cm := &ipv4.ControlMessage{IfIndex: c.ifIndex, Src: c.src}
	_, err := c.pc.WriteTo(b, cm, net.UDPAddrFromAddrPort(to))

	return err
}

func (c *udpConn) SetReadDeadline(t time.Time) error { return c.pc.SetReadDeadline(t) }

func (c *udpConn) Close() error { return c.pc.Close() }

// bindError names why a port could not be opened, as a status code.
func bindError(err error) string {
	switch {
	case errors.Is(err, syscall.EADDRINUSE):
		return dhcpconf.ErrPort
	case errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		return dhcpconf.ErrPermission
	default:
		return dhcpconf.ErrSocket
	}
}
