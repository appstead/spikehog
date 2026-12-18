package panel

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/config"
)

// upstreamProbeTimeout bounds the test query to one server.
const upstreamProbeTimeout = 3 * time.Second

// maxDoHAnswer bounds a DoH answer the probe reads; a DNS message fits in 64 KiB.
const maxDoHAnswer = 64 << 10

// upstreamProbe checks that a default upstream of cfg answers DNS; an error means none does.
type upstreamProbe func(ctx context.Context, cfg *config.Config) error

// errNoUpstreamAnswers: none of the default upstreams answered the test query.
var errNoUpstreamAnswers = errors.New("no DNS server answers")

// errNotProbed: the probe cannot ask this kind of server, so it cannot say the server is dead.
var errNotProbed = errors.New("not probed")

// probeUpstreams asks every default upstream of cfg for example.com A at once; one usable answer is enough.
// It uses miekg/dns, not Blocky's resolver package, which doubles the panel's binary and its memory at rest.
// DoQ and fingerprint-pinned servers are not asked, and one of them in the list lets the change through.
func probeUpstreams(timeout time.Duration) upstreamProbe {
	return func(ctx context.Context, cfg *config.Config) error {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		servers := cfg.Upstreams.Groups[upstreamDefaultGroup]
		results := make(chan error, len(servers)) // buffered: the losers finish after the return

		for _, u := range servers {
			go func() { results <- probeUpstream(ctx, u) }()
		}

		var errs []error

		unprobed := false

		for range servers {
			err := <-results

			switch {
			case err == nil:
				return nil
			case errors.Is(err, errNotProbed):
				unprobed = true
			default:
				errs = append(errs, err)
			}
		}

		if unprobed || len(errs) == 0 {
			return nil
		}

		return fmt.Errorf("%w: %w", errNoUpstreamAnswers, errors.Join(errs...))
	}
}

// probeUpstream asks one server; nil means it gave an answer Blocky can use.
func probeUpstream(ctx context.Context, u config.Upstream) error {
	if len(u.CertificateFingerprints) > 0 {
		return errNotProbed
	}

	q := new(dns.Msg)
	q.SetQuestion("example.com.", dns.TypeA)

	var (
		answer *dns.Msg
		err    error
	)

	switch u.Net {
	case config.NetProtocolTcpUdp:
		answer, _, err = (&dns.Client{Net: "udp"}).ExchangeContext(ctx, q, dialAddr(u))
	case config.NetProtocolTcpTls:
		c := &dns.Client{Net: "tcp-tls", TLSConfig: &tls.Config{ServerName: serverName(u), MinVersion: tls.VersionTLS12}}
		answer, _, err = c.ExchangeContext(ctx, q, dialAddr(u))
	case config.NetProtocolHttps:
		answer, err = exchangeDoH(ctx, q, u)
	case config.NetProtocolQuic:
		return errNotProbed
	default:
		return errNotProbed
	}

	if err != nil {
		return fmt.Errorf("%s: %w", u, err)
	}

	if answer.Rcode == dns.RcodeServerFailure || answer.Rcode == dns.RcodeRefused {
		return fmt.Errorf("%s: answered %s", u, dns.RcodeToString[answer.Rcode])
	}

	return nil
}

// exchangeDoH sends q as an RFC 8484 POST.
func exchangeDoH(ctx context.Context, q *dns.Msg, u config.Upstream) (*dns.Msg, error) {
	packed, err := q.Pack()
	if err != nil {
		return nil, err
	}

	addr := dialAddr(u)
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{ServerName: serverName(u), MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer

			return d.DialContext(ctx, network, addr)
		},
		ForceAttemptHTTP2: true,
	}
	defer transport.CloseIdleConnections()

	url := "https://" + net.JoinHostPort(u.Host, strconv.Itoa(int(u.Port))) + u.Path

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")

	res, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxDoHAnswer))
	if err != nil {
		return nil, err
	}

	answer := new(dns.Msg)
	if err := answer.Unpack(body); err != nil {
		return nil, fmt.Errorf("unreadable answer: %w", err)
	}

	return answer, nil
}

// dialAddr is where to connect: the stamp's address when it carries one, else the host, which the
// system resolver looks up.
func dialAddr(u config.Upstream) string {
	host := u.Host
	if len(u.IPs) > 0 {
		host = u.IPs[0].String()
	}

	return net.JoinHostPort(host, strconv.Itoa(int(u.Port)))
}

func serverName(u config.Upstream) string {
	if u.CommonName != "" {
		return u.CommonName
	}

	return u.Host
}

// checkCustomUpstreams asks the servers of a change to provider custom: settings Blocky accepts can still
// name servers that never answer, and Blocky then starts anyway and fails every query of the network.
func (o *Ops) checkCustomUpstreams(ctx context.Context, change settingsChange, cfg *config.Config) error {
	if change.Provider == nil || *change.Provider != ProviderCustom {
		return nil
	}

	probe := o.settings.probe
	if probe == nil {
		probe = probeUpstreams(upstreamProbeTimeout)
	}

	if err := probe(ctx, cfg); err != nil {
		o.log.Warn("Ops.checkCustomUpstreams: the DNS servers do not answer", "error", err)

		return &SettingsError{Code: codeBadUpstream, Message: "none of the DNS servers answers queries"}
	}

	return nil
}
