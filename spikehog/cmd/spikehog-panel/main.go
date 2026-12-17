// Command spikehog-panel serves the spikehog web panel next to Blocky.
//
//	spikehog-panel                  run the panel
//	spikehog-panel healthcheck      exit 0 if the panel answers (docker HEALTHCHECK)
//	spikehog-panel reset-password   forget the password and revoke the access tokens; the panel asks for a new password
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/0xERR0R/blocky/spikehog/panel"
)

const (
	readHeaderTimeout  = 10 * time.Second
	readTimeout        = 30 * time.Second
	writeTimeout       = time.Minute
	idleTimeout        = 2 * time.Minute
	shutdownTimeout    = 5 * time.Second
	healthcheckTimeout = 3 * time.Second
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
		err = panel.ResetPassword(cfg.PanelDir())
		if err == nil {
			fmt.Println("Password removed and access tokens revoked. Open the panel to set a new password.")
		}
	default:
		err = fmt.Errorf("unknown command %q (use: healthcheck, reset-password)", cmd)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "spikehog-panel:", err)
		os.Exit(1)
	}
}

func serve(cfg panel.Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, closeDeps, err := newServer(cfg, log)
	if err != nil {
		return err
	}
	defer closeDeps()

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

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := httpSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}

// newServer loads the panel's state and wires the server.
func newServer(cfg panel.Config, log *slog.Logger) (*panel.Server, func(), error) {
	auth, err := panel.LoadAuth(cfg.PanelDir())
	if err != nil {
		return nil, nil, err
	}

	tokens, err := panel.LoadTokens(cfg.PanelDir(), log)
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

	rules, err := panel.LoadRules(panel.RulesPathsFor(cfg), devices.ProfileEntries())
	if err != nil {
		_ = queries.Close()

		return nil, nil, err
	}

	srv := panel.NewServer(cfg, panel.Deps{
		Auth:    auth,
		Tokens:  tokens,
		Blocky:  panel.NewBlocky(cfg.BlockyURL),
		Queries: queries,
		Rules:   rules,
		Devices: devices,
		UI:      panel.UI(),
		Log:     log,
	})

	return srv, func() { _ = queries.Close() }, nil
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
