package panel

import (
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testNames(ips ...string) HostNames {
	names := HostNames{DNS: []string{"localhost", "nas", "nas.local"}}
	for _, ip := range ips {
		names.IPs = append(names.IPs, net.ParseIP(ip))
	}

	return names
}

// loadTestTLS makes the panel's certificate for names, on a clock the test moves.
func loadTestTLS(t *testing.T, dir string, names *HostNames, now *time.Time) *PanelTLS {
	t.Helper()

	certs := &PanelTLS{dir: filepath.Join(dir, tlsDirName), names: func() HostNames { return *names },
		now: func() time.Time { return *now }, log: slog.New(slog.DiscardHandler)}
	if err := certs.Refresh(); err != nil {
		t.Fatal(err)
	}

	return certs
}

// verify checks the served certificate the way a device that trusts the CA does.
func verify(certs *PanelTLS, name string, at time.Time) error {
	c, err := certs.GetCertificate(nil)
	if err != nil {
		return err
	}

	roots := x509.NewCertPool()
	roots.AddCert(certs.ca)

	_, err = c.Leaf.Verify(x509.VerifyOptions{DNSName: name, Roots: roots, CurrentTime: at})

	return err
}

func TestTheCertificateIsTrustedForTheHostsNamesAndAddresses(t *testing.T) {
	dir := t.TempDir()
	names, now := testNames("127.0.0.1", "192.168.1.5"), time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	certs := loadTestTLS(t, dir, &names, &now)

	for _, name := range []string{"nas.local", "nas", "localhost", "192.168.1.5", "127.0.0.1"} {
		if err := verify(certs, name, now); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := verify(certs, "192.168.1.6", now); err == nil {
		t.Error("an address the host does not have is trusted")
	}

	for _, f := range []string{caFile, caKeyFile, leafFile, leafKey} {
		info, err := os.Stat(filepath.Join(dir, tlsDirName, f))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != secretFileMode {
			t.Errorf("%s: mode %v", f, info.Mode().Perm())
		}
	}

	fp, err := ReadCAFingerprint(dir)
	if err != nil || fp != certs.Fingerprint() || len(fp) != 95 {
		t.Errorf("installer's fingerprint %q (%v), panel's %q", fp, err, certs.Fingerprint())
	}
}

func TestTheCACannotVouchForAPublicSite(t *testing.T) {
	names, now := testNames("192.168.1.5"), time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	certs := loadTestTLS(t, t.TempDir(), &names, &now)

	// what someone holding the CA's key would sign
	forged := &x509.Certificate{
		SerialNumber: big.NewInt(42), Subject: pkix.Name{CommonName: "bank"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(day),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{"bank.example.com"}, IPAddresses: []net.IP{net.ParseIP("8.8.8.8")},
	}
	der, err := x509.CreateCertificate(rand.Reader, forged, certs.ca, &certs.caKey.PublicKey, certs.caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)

	roots := x509.NewCertPool()
	roots.AddCert(certs.ca)

	for _, name := range []string{"bank.example.com", "8.8.8.8"} {
		if _, err := leaf.Verify(x509.VerifyOptions{DNSName: name, Roots: roots, CurrentTime: now}); err == nil {
			t.Errorf("a certificate for %s signed by the panel's CA is trusted", name)
		}
	}
}

func TestANewAddressGetsANewCertificateFromTheSameCA(t *testing.T) {
	dir := t.TempDir()
	names, now := testNames("192.168.1.5"), time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	certs := loadTestTLS(t, dir, &names, &now)
	before := certs.Fingerprint()

	names = testNames("192.168.1.77")
	if err := certs.Refresh(); err != nil {
		t.Fatal(err)
	}

	if certs.Fingerprint() != before {
		t.Error("the CA changed with the address: every device would have to trust it again")
	}
	if err := verify(certs, "192.168.1.77", now); err != nil {
		t.Errorf("new address: %v", err)
	}
}

func TestTheCertificateIsRenewedBeforeItEndsAndKeptAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	names, now := testNames("192.168.1.5"), time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	certs := loadTestTLS(t, dir, &names, &now)
	first, _ := certs.GetCertificate(nil)

	// a restart reads both back
	again := loadTestTLS(t, dir, &names, &now)
	if again.Fingerprint() != certs.Fingerprint() {
		t.Fatal("a restart made a new CA")
	}
	if c, _ := again.GetCertificate(nil); c.Leaf.SerialNumber.Cmp(first.Leaf.SerialNumber) != 0 || len(c.Certificate) != 2 {
		t.Fatalf("a restart issued a new certificate, or serves no chain (%d)", len(c.Certificate))
	}

	now = first.Leaf.NotAfter.Add(-renewBefore + time.Hour)
	if err := again.Refresh(); err != nil {
		t.Fatal(err)
	}

	if c, _ := again.GetCertificate(nil); !c.Leaf.NotAfter.After(first.Leaf.NotAfter) {
		t.Error("a certificate near its end was kept")
	}
	if err := verify(again, "nas.local", now); err != nil {
		t.Errorf("after renewal: %v", err)
	}
}

func TestANameTheCACannotSignGetsANewCA(t *testing.T) {
	names, now := testNames("192.168.1.5"), time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	certs := loadTestTLS(t, t.TempDir(), &names, &now)
	before := certs.Fingerprint()

	// SPIKEHOG_PANEL_HOSTS got a name of a domain the user owns
	names.DNS = append(names.DNS, "panel.example.com")
	if err := certs.Refresh(); err != nil {
		t.Fatal(err)
	}

	if certs.Fingerprint() == before {
		t.Fatal("the CA was kept, and it cannot sign the new name")
	}
	if err := verify(certs, "panel.example.com", now); err != nil {
		t.Errorf("new name: %v", err)
	}
}
