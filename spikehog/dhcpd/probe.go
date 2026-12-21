package dhcpd

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
)

const (
	// probeWait is how long a probe listens for offers; home routers answer within a second.
	probeWait = 3 * time.Second

	macLen = 6
	// the first octet's bits that mark a MAC address as multicast and as locally administered
	multicastBit, localBit = 0x01, 0x02
)

// probe sends a DHCPDISCOVER through conn, which listens on the client port, and returns the servers that
// offered an address, leaving out own (this machine's addresses).
func probe(conn packetConn, own map[netip.Addr]bool, wait time.Duration) ([]netip.Addr, error) {
	disc, err := dhcpv4.NewDiscovery(probeMAC(), dhcpv4.WithBroadcast(true))
	if err != nil {
		return nil, fmt.Errorf("build a discover: %w", err)
	}

	to := netip.AddrPortFrom(netip.AddrFrom4([4]byte{255, 255, 255, 255}), serverPort)
	if err := conn.WriteTo(disc.ToBytes(), to); err != nil {
		return nil, fmt.Errorf("send a discover: %w", err)
	}

	if err := conn.SetReadDeadline(time.Now().Add(wait)); err != nil {
		return nil, fmt.Errorf("set a deadline: %w", err)
	}

	var servers []netip.Addr

	buf := make([]byte, maxPacket)

	for {
		n, _, src, err := conn.ReadFrom(buf)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return servers, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read offers: %w", err)
		}

		offer, err := dhcpv4.FromBytes(buf[:n])
		if err != nil || offer.OpCode != dhcpv4.OpcodeBootReply || offer.TransactionID != disc.TransactionID ||
			offer.MessageType() != dhcpv4.MessageTypeOffer {
			continue
		}

		server := addr(offer.ServerIdentifier())
		if !server.IsValid() {
			server = src.Addr()
		}

		if server.IsValid() && !own[server] && !slices.Contains(servers, server) {
			servers = append(servers, server)
		}
	}
}

// probeMAC is a random, locally administered address, so the probe takes no device's place in a lease table.
func probeMAC() net.HardwareAddr {
	mac := make(net.HardwareAddr, macLen)
	_, _ = rand.Read(mac) // crypto/rand.Read never fails

	mac[0] = mac[0]&^multicastBit | localBit

	return mac
}
