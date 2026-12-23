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
	macLen = 6
	// the first octet's bits that mark a MAC address as multicast and as locally administered
	multicastBit, localBit = 0x01, 0x02
)

// probeRounds are how long each DISCOVER is waited on: 10 s in all. dnsmasq, in many home routers, pings a
// fresh address for about 3 s before it offers it.
func probeRounds() []time.Duration {
	return []time.Duration{3 * time.Second, 3 * time.Second, 4 * time.Second}
}

// probe sends the same DHCPDISCOVER through conn, which listens on the client port, at the start of each
// round, and returns the servers that offered an address, leaving out own (this machine's addresses). It
// ends with the first round that found one.
func probe(conn packetConn, own map[netip.Addr]bool, rounds []time.Duration) ([]netip.Addr, error) {
	disc, err := dhcpv4.NewDiscovery(probeMAC(), dhcpv4.WithBroadcast(true))
	if err != nil {
		return nil, fmt.Errorf("build a discover: %w", err)
	}

	to := netip.AddrPortFrom(netip.AddrFrom4([4]byte{255, 255, 255, 255}), serverPort)

	for _, wait := range rounds {
		if err := conn.WriteTo(disc.ToBytes(), to); err != nil {
			return nil, fmt.Errorf("send a discover: %w", err)
		}

		if err := conn.SetReadDeadline(time.Now().Add(wait)); err != nil {
			return nil, fmt.Errorf("set a deadline: %w", err)
		}

		servers, err := offers(conn, disc.TransactionID, own)
		if err != nil || len(servers) > 0 {
			return servers, err
		}
	}

	return nil, nil
}

// offers reads until conn's deadline and returns the servers that answered the transaction, without own.
func offers(conn packetConn, xid dhcpv4.TransactionID, own map[netip.Addr]bool) ([]netip.Addr, error) {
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
		if err != nil || offer.OpCode != dhcpv4.OpcodeBootReply || offer.TransactionID != xid ||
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
