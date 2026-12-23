// Command spikehog-panel serves the spikehog web panel next to Blocky.
//
//	spikehog-panel                  run the panel
//	spikehog-panel healthcheck      exit 0 if the panel answers (docker HEALTHCHECK)
//	spikehog-panel reset-password   forget the password, revoke the access tokens and passkeys; prints a new setup code
//	spikehog-panel setup-code       print the one-time code the first password needs (exit 1 once a password is set)
//	spikehog-panel ca-fingerprint   print the SHA-256 fingerprint of the panel's HTTPS certificate authority
//	spikehog-panel allow-http       turn "HTTPS only" off, when HTTPS stopped working
//	spikehog-panel verify-release SUMS SIG
//	                                exit 0 if SIG signs SUMS with the project's key (spikehog-update calls it)
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // the image is scratch: no zoneinfo, and kids schedules run on the TZ wall clock

	"github.com/0xERR0R/blocky/spikehog/panel"
	"github.com/0xERR0R/blocky/spikehog/releasekey"
)

const (
	readHeaderTimeout  = 10 * time.Second
	readTimeout        = 30 * time.Second
	writeTimeout       = time.Minute
	idleTimeout        = 2 * time.Minute
	shutdownTimeout    = 5 * time.Second
	healthcheckTimeout = 3 * time.Second
	// tlsRefreshEvery: the certificate follows a new address of the host within it.
	tlsRefreshEvery = time.Hour
)

func main() {
	cfg := panel.ConfigFromEnv()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	var err error

	switch cmd {
	case "":
		err = serve(cfg, log)
	case "healthcheck":
		err = healthcheck(cfg)
	case "reset-password":
		err = resetPassword(cfg, os.Stdout)
	case "setup-code":
		err = printSetupCode(cfg, os.Stdout)
	case "ca-fingerprint":
		err = printCAFingerprint(cfg, os.Stdout)
	case "allow-http":
		err = allowHTTP(cfg, os.Stdout)
	case "verify-release":
		err = verifyRelease(os.Args[2:], os.Stderr)
	default:
		err = fmt.Errorf("unknown command %q (use: healthcheck, reset-password, setup-code, ca-fingerprint, "+
			"allow-http, verify-release)", cmd)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "spikehog-panel:", err)
		os.Exit(1)
	}
}

func serve(cfg panel.Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	certs := loadTLS(cfg, log)

	srv, closeDeps, err := newServer(cfg, certs, log)
	if err != nil {
		return err
	}
	defer closeDeps()

	// the background pass reads the query log and writes devices.json: it must end before closeDeps runs
	bgCtx, stopBackground := context.WithCancel(ctx)

	var background sync.WaitGroup

	background.Go(func() { srv.RunBackground(bgCtx) })

	if certs != nil {
		background.Go(func() { refreshTLS(bgCtx, certs, log) })
	}

	defer background.Wait()
	defer stopBackground()

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}

	errCh := make(chan error, 1)

	go func() {
		log.Info("panel listening", "addr", cfg.Listen, "blocky", cfg.BlockyURL)
		errCh <- httpSrv.ListenAndServe()
	}()

	httpsSrv := serveTLS(ctx, cfg, certs, httpSrv.Handler, log)

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	return shutdown(httpSrv, httpsSrv, log)
}

// shutdown stops both servers; HTTPS (nil when it is off) failing to stop cleanly is only logged.
func shutdown(httpSrv, httpsSrv *http.Server, log *slog.Logger) error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if httpsSrv != nil {
		if err := httpsSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Warn("panel HTTPS did not stop cleanly", "error", err)
		}
	}

	if err := httpSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}

// loadTLS loads the panel's certificate; nil turns HTTPS off, which leaves plain HTTP working.
func loadTLS(cfg panel.Config, log *slog.Logger) *panel.PanelTLS {
	if cfg.TLSListen == panel.TLSOff {
		return nil
	}

	names := func() panel.HostNames { return panel.WithOwnLocalNames(cfg, panel.SystemHostNames(cfg.AllowedHosts)) }

	certs, err := panel.LoadTLS(cfg.PanelDir(), names, log)
	if err != nil {
		log.Error("panel HTTPS is off: the certificate cannot be made", "error", err)

		return nil
	}

	return certs
}

// serveTLS starts the panel's HTTPS next to plain HTTP. A port in use or a failure later only turns HTTPS
// off: plain HTTP stops redirecting to it (PanelTLS.Serving) and keeps working.
func serveTLS(ctx context.Context, cfg panel.Config, certs *panel.PanelTLS, handler http.Handler,
	log *slog.Logger,
) *http.Server {
	if certs == nil {
		return nil
	}

	srv := &http.Server{
		Addr:              cfg.TLSListen,
		Handler:           handler,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: certs.GetCertificate},
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}

	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.TLSListen)
	if err != nil {
		log.Error("panel HTTPS is off: its port cannot be opened", "addr", cfg.TLSListen, "error", err)

		return nil
	}

	certs.SetServing(true)
	log.Info("panel HTTPS listening", "addr", cfg.TLSListen, "caFingerprint", certs.Fingerprint())

	go func() {
		err := srv.ServeTLS(ln, "", "")
		certs.SetServing(false)

		if !errors.Is(err, http.ErrServerClosed) {
			log.Error("panel HTTPS stopped", "error", err)
		}
	}()

	return srv
}

func refreshTLS(ctx context.Context, certs *panel.PanelTLS, log *slog.Logger) {
	ticker := time.NewTicker(tlsRefreshEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := certs.Refresh(); err != nil {
				log.Error("panel HTTPS: the certificate cannot be renewed", "error", err)
			}
		}
	}
}

// newServer loads the panel's state and wires the server.
func newServer(cfg panel.Config, certs *panel.PanelTLS, log *slog.Logger) (*panel.Server, func(), error) {
	auth, err := panel.LoadAuth(cfg.PanelDir())
	if err != nil {
		return nil, nil, err
	}

	if !auth.IsSetUp() {
		code, _, err := panel.EnsureSetupCode(cfg.PanelDir())
		if err != nil {
			return nil, nil, err
		}
		// Logged on purpose: the container log is the server's console, and whoever reads it runs the server.
		log.Info("panel setup: enter this setup code with the first password", "setupCode", code)
	}

	tokens, err := panel.LoadTokens(cfg.PanelDir(), log)
	if err != nil {
		return nil, nil, err
	}

	passkeys, err := panel.LoadPasskeys(cfg.PanelDir(), log)
	if err != nil {
		return nil, nil, err
	}

	queries, err := panel.NewQueryLog(cfg.QueryLogPath())
	if err != nil {
		return nil, nil, err
	}

	devices, err := panel.LoadDevices(cfg.PanelDir())
	if err != nil {
		_ = queries.Close()

		return nil, nil, err
	}

	rules, err := panel.LoadRules(panel.RulesPathsFor(cfg), devices.Profiles())
	if err != nil {
		_ = queries.Close()

		return nil, nil, err
	}

	srv := panel.NewServer(cfg, panel.Deps{
		Auth:     auth,
		Tokens:   tokens,
		Passkeys: passkeys,
		Blocky:   panel.NewBlocky(cfg.BlockyURL),
		Queries:  queries,
		Rules:    rules,
		Devices:  devices,
		UI:       panel.UI(),
		Log:      log,
		TLS:      certs,
	})

	return srv, func() { _ = queries.Close() }, nil
}

func resetPassword(cfg panel.Config, out io.Writer) error {
	if err := panel.ResetPassword(cfg.PanelDir()); err != nil {
		return err
	}

	code, err := panel.NewSetupCode(cfg.PanelDir())
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "Password removed, access tokens and passkeys revoked. Open the panel and set a new "+
		"password with the setup code %s\n", code)

	return err
}

var errAlreadySetUp = errors.New("the password is already set; no setup code is needed (reset-password starts over)")

// printSetupCode prints only the code, so the installer can capture it.
func printSetupCode(cfg panel.Config, out io.Writer) error {
	auth, err := panel.LoadAuth(cfg.PanelDir())
	if err != nil {
		return err
	}
	if auth.IsSetUp() {
		return errAlreadySetUp
	}

	code, _, err := panel.EnsureSetupCode(cfg.PanelDir())
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(out, code)

	return err
}

// printCAFingerprint prints only the fingerprint, so the installer can capture it.
func printCAFingerprint(cfg panel.Config, out io.Writer) error {
	fp, err := panel.ReadCAFingerprint(cfg.PanelDir())
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(out, fp)

	return err
}

func allowHTTP(cfg panel.Config, out io.Writer) error {
	if err := panel.AllowHTTP(cfg.PanelDir()); err != nil {
		return err
	}

	_, err := fmt.Fprintln(out, "HTTPS only is off: the panel answers plain HTTP again within 10 seconds. A browser "+
		"that got HSTS keeps HTTPS for that address; open the panel by another name or IP address, or clear "+
		"the site's data in the browser.")

	return err
}

// verifyRelease checks the files SHA256SUMS and SHA256SUMS.sig of a release. A build without a release key
// warns and accepts: until the project signs its releases, the checksums are all there is.
func verifyRelease(args []string, warn io.Writer) error {
	const files = 2
	if len(args) != files {
		return errors.New("use: verify-release SHA256SUMS SHA256SUMS.sig")
	}

	sums, err := os.ReadFile(args[0]) //nolint:gosec // G703: spikehog-update names the files it downloaded
	if err != nil {
		return err
	}

	sig, err := os.ReadFile(args[1]) //nolint:gosec // G703: spikehog-update names the files it downloaded
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	err = releasekey.Verify(sums, sig)
	if errors.Is(err, releasekey.ErrNoKey) {
		_, err = fmt.Fprintln(warn, "spikehog-panel: the release's signature is not checked:", err)
	}

	return err
}

func healthcheck(cfg panel.Config) error {
	_, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), healthcheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/healthz", nil)
	if err != nil {
		return err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: %s", resp.Status)
	}

	return nil
}
