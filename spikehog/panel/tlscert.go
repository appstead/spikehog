package panel

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	caValidity   = 10 * 365 * day
	leafValidity = 397 * day // Apple refuses TLS certificates valid for more than 825 days; browsers, 398
	// renewBefore: a certificate this close to its end is replaced.
	renewBefore = 30 * day
	serialBits  = 128

	caFile     = "ca.pem"
	caKeyFile  = "ca-key.pem"
	leafFile   = "cert.pem"
	leafKey    = "key.pem"
	pemCert    = "CERTIFICATE"
	pemKey     = "PRIVATE KEY"
	caName     = "spikehog local CA"
	tlsDirName = "tls"
	bitsInByte = 8
	localhost  = "localhost"
)

// localDomains are the names the CA may sign besides the host's own: the ones only a LAN resolves.
func localDomains() []string {
	return []string{localhost, "local", "lan", "home.arpa", "internal"}
}

// privateRanges are the addresses the CA may sign besides the host's own.
func privateRanges() []*net.IPNet {
	cidrs := []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10",
		"169.254.0.0/16", "::1/128", "fc00::/7", "fe80::/10"}
	out := make([]*net.IPNet, 0, len(cidrs))

	for _, cidr := range cidrs {
		_, n, _ := net.ParseCIDR(cidr)
		out = append(out, n)
	}

	return out
}

// HostNames are the names and addresses the panel's certificate is for.
type HostNames struct {
	DNS []string
	IPs []net.IP
	// Asked are the names in DNS the user set up: only for them a CA that cannot sign one is replaced.
	Asked []string
}

func (h HostNames) key() string {
	parts := slices.Clone(h.DNS)
	for _, ip := range h.IPs {
		parts = append(parts, ip.String())
	}

	slices.Sort(parts)

	return strings.Join(parts, ",")
}

// SystemHostNames are this host's: localhost, its host name (also as .local and .lan), the extra names
// (SPIKEHOG_PANEL_HOSTS) and the addresses of its interfaces but IPv6 link-local ones, which need a zone,
// and public IPv6 ones, which change by themselves (privacy addresses, a new prefix from the provider).
func SystemHostNames(extra []string) HostNames {
	names := []string{localhost}

	if h, err := os.Hostname(); err == nil && h != "" {
		h = strings.TrimSuffix(strings.ToLower(h), ".")
		names = append(names, h)

		if !strings.Contains(h, ".") {
			names = append(names, h+".local", h+".lan")
		}
	}

	names = append(names, extra...)

	var ips []net.IP

	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && !n.IP.IsLinkLocalUnicast() && !publicIPv6(n.IP) {
				ips = append(ips, n.IP)
			}
		}
	}

	slices.Sort(names)

	return HostNames{DNS: slices.Compact(names), IPs: ips, Asked: extra}
}

func publicIPv6(ip net.IP) bool {
	return ip.To4() == nil && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
}

// PanelTLS is the panel's own certificate authority, kept in panel/tls, and the certificate it issues for
// this host. The CA may sign only local names and private addresses (name constraints), so its key in the
// wrong hands cannot impersonate a public site to a phone that trusts it.
type PanelTLS struct {
	dir   string
	names func() HostNames
	now   func() time.Time
	log   *slog.Logger

	mu    sync.Mutex
	ca    *x509.Certificate
	caKey *ecdsa.PrivateKey

	cert    atomic.Pointer[tls.Certificate]
	serving atomic.Bool
}

// LoadTLS loads or creates the CA and the host's certificate in panelDir/tls.
func LoadTLS(panelDir string, names func() HostNames, log *slog.Logger) (*PanelTLS, error) {
	t := &PanelTLS{dir: filepath.Join(panelDir, tlsDirName), names: names, now: time.Now, log: log}

	return t, t.Refresh()
}

// Refresh issues a new certificate when the host's names or addresses changed or it nears its end. A new CA,
// which every device must trust again, comes only when the old one nears its end or cannot sign a name the
// user asked for; anything else it cannot sign is left out of the certificate.
func (t *PanelTLS) Refresh() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	names := t.names()

	if t.ca == nil {
		if err := t.loadCA(); err != nil {
			return err
		}
	}

	if t.ca == nil || t.now().Add(renewBefore).After(t.ca.NotAfter) || !permitsAll(t.ca, names.Asked) {
		if t.ca != nil {
			t.log.Warn("PanelTLS.Refresh: a new certificate authority replaces the old one; trust it again on "+
				"your devices", "names", names.key())
		}

		if err := t.newCA(names); err != nil {
			return err
		}
	}

	signable, left := signableNames(t.ca, names)
	if cur := t.currentLeaf(); cur != nil && t.leafFits(cur, signable) {
		return nil
	}

	if left != "" {
		t.log.Warn("PanelTLS.Refresh: the certificate leaves out what its authority may not sign", "names", left)
	}

	return t.issue(signable)
}

func (t *PanelTLS) currentLeaf() *x509.Certificate {
	if c := t.cert.Load(); c != nil {
		return c.Leaf
	}

	pair, err := tls.LoadX509KeyPair(filepath.Join(t.dir, leafFile), filepath.Join(t.dir, leafKey))
	if err != nil {
		return nil
	}

	// the chain lets a device that trusts the CA verify without having the certificate itself
	if t.ca != nil {
		pair.Certificate = append(pair.Certificate, t.ca.Raw)
	}

	t.cert.Store(&pair)

	return pair.Leaf
}

func (t *PanelTLS) leafFits(leaf *x509.Certificate, names HostNames) bool {
	if leaf == nil || t.now().Add(renewBefore).After(leaf.NotAfter) || leaf.CheckSignatureFrom(t.ca) != nil {
		return false
	}

	return HostNames{DNS: leaf.DNSNames, IPs: leaf.IPAddresses}.key() == names.key()
}

// loadCA reads the CA; t.ca stays nil when there is none, or its files hold no usable one. A file that
// cannot be read is an error instead: the CA in it may be fine, and a new one must not overwrite it.
func (t *PanelTLS) loadCA() error {
	files := [2][]byte{}

	for i, name := range []string{caFile, caKeyFile} {
		raw, err := os.ReadFile(filepath.Join(t.dir, name))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("read the certificate authority: %w", err)
		}

		files[i] = raw
	}

	pair, err := tls.X509KeyPair(files[0], files[1])
	if err != nil {
		t.log.Warn("PanelTLS.loadCA: the certificate authority is damaged; making a new one", "error", err)

		return nil
	}

	if key, ok := pair.PrivateKey.(*ecdsa.PrivateKey); ok && pair.Leaf.IsCA {
		t.ca, t.caKey = pair.Leaf, key
	}

	return nil
}

func (t *PanelTLS) newCA(names HostNames) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate the CA key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), serialBits))
	if err != nil {
		return fmt.Errorf("generate a serial number: %w", err)
	}

	now := t.now()
	tmpl := &x509.Certificate{
		SerialNumber:                serial,
		Subject:                     pkix.Name{CommonName: caName, Organization: []string{"spikehog"}},
		NotBefore:                   now.Add(-time.Hour),
		NotAfter:                    now.Add(caValidity),
		KeyUsage:                    x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid:       true,
		IsCA:                        true,
		MaxPathLenZero:              true,
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         permittedDomains(names),
		PermittedIPRanges:           permittedRanges(names),
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return fmt.Errorf("create the CA: %w", err)
	}

	ca, err := x509.ParseCertificate(der)
	if err != nil {
		return fmt.Errorf("parse the CA: %w", err)
	}

	if err := t.save(caFile, caKeyFile, der, key); err != nil {
		return err
	}

	t.ca, t.caKey = ca, key
	t.cert.Store(nil)

	return nil
}

func (t *PanelTLS) issue(names HostNames) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate the certificate key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), serialBits))
	if err != nil {
		return fmt.Errorf("generate a serial number: %w", err)
	}

	now := t.now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "spikehog panel"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(leafValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     names.DNS,
		IPAddresses:  names.IPs,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, t.ca, &key.PublicKey, t.caKey)
	if err != nil {
		return fmt.Errorf("create the certificate: %w", err)
	}

	if err := t.save(leafFile, leafKey, der, key); err != nil {
		return err
	}

	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return fmt.Errorf("parse the certificate: %w", err)
	}

	// the chain lets a device that trusts the CA verify without having the certificate itself
	t.cert.Store(&tls.Certificate{Certificate: [][]byte{der, t.ca.Raw}, PrivateKey: key, Leaf: leaf})
	t.log.Info("PanelTLS.issue: a certificate for the panel was issued", "names", names.key(),
		"until", leaf.NotAfter.UTC().Format(time.DateOnly))

	return nil
}

func (t *PanelTLS) save(certName, keyName string, der []byte, key *ecdsa.PrivateKey) error {
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("encode a key: %w", err)
	}

	if err := writeFileAtomic(filepath.Join(t.dir, keyName), pem.EncodeToMemory(&pem.Block{Type: pemKey,
		Bytes: keyDER}), secretFileMode); err != nil {
		return err
	}

	return writeFileAtomic(filepath.Join(t.dir, certName), pem.EncodeToMemory(&pem.Block{Type: pemCert,
		Bytes: der}), secretFileMode)
}

func permittedDomains(names HostNames) []string {
	out := localDomains()

	for _, n := range names.DNS {
		n = strings.TrimPrefix(n, "*.")
		if !permitsDNS(out, n) {
			out = append(out, n)
		}
	}

	return out
}

func permittedRanges(names HostNames) []*net.IPNet {
	out := privateRanges()

	for _, ip := range names.IPs {
		if !permitsIP(out, ip) {
			bits := bitsInByte * net.IPv6len
			if ip.To4() != nil {
				ip, bits = ip.To4(), bitsInByte*net.IPv4len
			}

			out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
		}
	}

	return out
}

// permitsAll reports whether ca's name constraints cover every one of names.
func permitsAll(ca *x509.Certificate, names []string) bool {
	return !slices.ContainsFunc(names, func(n string) bool {
		return !permitsDNS(ca.PermittedDNSDomains, strings.TrimPrefix(n, "*."))
	})
}

// signableNames are the names and addresses ca's name constraints cover, and the others as text.
func signableNames(ca *x509.Certificate, names HostNames) (HostNames, string) {
	var out, left HostNames

	for _, n := range names.DNS {
		if permitsAll(ca, []string{n}) {
			out.DNS = append(out.DNS, n)
		} else {
			left.DNS = append(left.DNS, n)
		}
	}

	for _, ip := range names.IPs {
		if permitsIP(ca.PermittedIPRanges, ip) {
			out.IPs = append(out.IPs, ip)
		} else {
			left.IPs = append(left.IPs, ip)
		}
	}

	return out, left.key()
}

// permitsDNS matches the way x509 name constraints do: a domain covers itself and its subdomains.
func permitsDNS(domains []string, name string) bool {
	for _, d := range domains {
		if name == d || strings.HasSuffix(name, "."+d) {
			return true
		}
	}

	return false
}

func permitsIP(ranges []*net.IPNet, ip net.IP) bool {
	for _, r := range ranges {
		if r.Contains(ip) {
			return true
		}
	}

	return false
}

// GetCertificate is tls.Config's: the host's certificate as Refresh left it.
func (t *PanelTLS) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c := t.cert.Load()
	if c == nil {
		return nil, errors.New("no certificate")
	}

	return c, nil
}

// CADER is the CA certificate, for devices to trust.
func (t *PanelTLS) CADER() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.ca.Raw
}

// Fingerprint is the CA's SHA-256 fingerprint the way browsers show it (AB:CD:…).
func (t *PanelTLS) Fingerprint() string {
	return fingerprint(t.CADER())
}

func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)

	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}

	return strings.Join(parts, ":")
}

// SetServing records whether the HTTPS server is up: plain HTTP redirects to it only then.
func (t *PanelTLS) SetServing(on bool) { t.serving.Store(on) }

// Serving reports SetServing's last value.
func (t *PanelTLS) Serving() bool { return t.serving.Load() }

// ReadCAFingerprint is the fingerprint of the CA in panelDir, for the installer; the panel creates the CA
// when it starts.
func ReadCAFingerprint(panelDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(panelDir, tlsDirName, caFile))
	if err != nil {
		return "", fmt.Errorf("read the CA (the panel creates it when it starts): %w", err)
	}

	block, _ := pem.Decode(raw)
	if block == nil || block.Type != pemCert {
		return "", errors.New("the CA file holds no certificate")
	}

	return fingerprint(block.Bytes), nil
}
