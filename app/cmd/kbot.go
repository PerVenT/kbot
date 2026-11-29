/*
Copyright © 2026 NAME HERE <EMAIL ADDRESS>
*/
package cmd

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/cobra"

	"kbot/internal/auth"
	"kbot/internal/bot"
	"kbot/internal/config"
	"kbot/internal/k8s"
	"kbot/internal/logstream"
	"kbot/internal/oidc"
	"kbot/internal/session"
	"kbot/internal/ui"
	"kbot/internal/ui/screens"
)

// kbotCmd represents the kbot command
var kbotCmd = &cobra.Command{
	Use:     "kbot",
	Aliases: []string{"start"},
	Short:   "Telegram bot for Kubernetes, acting under each user's own identity",
	RunE: func(cmd *cobra.Command, args []string) error {
		log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
		log.Info("kbot starting", "version", appVersion)
		return runBot(log)
	},
}

// oidcHTTPClient trusts OIDC_CA_FILE (home-lab root) in addition to the system pool.
func oidcHTTPClient(caFile string) (*http.Client, error) {
	if caFile == "" {
		return &http.Client{Timeout: 15 * time.Second}, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("OIDC_CA_FILE: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("OIDC_CA_FILE: no certificates found")
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}},
	}, nil
}

// newOIDC retries discovery: the provider may still be starting.
func newOIDC(ctx context.Context, cfg oidc.Config, log *slog.Logger) (*oidc.Client, error) {
	var err error
	for i := 0; i < 12; i++ {
		var c *oidc.Client
		if c, err = oidc.New(ctx, cfg); err == nil {
			return c, nil
		}
		log.Warn("oidc discovery failed, retrying", "error", err.Error())
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	return nil, err
}

func runBot(log *slog.Logger) error {
	cfg, err := config.Load(config.OSEnv(func(m string) { log.Warn(m) }))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	httpc, err := oidcHTTPClient(cfg.OIDCCAFile)
	if err != nil {
		return err
	}
	oc, err := newOIDC(ctx, oidc.Config{
		Issuer: cfg.OIDCIssuer, DeviceAuthURL: cfg.OIDCDeviceAuthURL, ClientID: cfg.OIDCClientID,
		ClientSecret: cfg.OIDCClientSecret, Scopes: cfg.OIDCScopes,
		UsernameClaim: cfg.UsernameClaim, GroupsClaim: cfg.GroupsClaim, HTTP: httpc,
	}, log)
	if err != nil {
		return err
	}

	ropts, err := cfg.RedisOptions()
	if err != nil {
		return err
	}
	rdb := redis.NewClient(ropts)
	defer rdb.Close()
	store := session.New(rdb, cfg.RedisKeyPrefix, cfg.SessionKey)
	authSvc := auth.NewService(oc, store, cfg.AllowedIDs, cfg.SessionMaxAge)

	clients, err := k8s.NewClients(cfg.K8sAPIURL, cfg.K8sCAFile)
	if err != nil {
		return err
	}
	// followed logs must not be cut by the per-request timeout
	streamClients, err := k8s.NewStreamClients(cfg.K8sAPIURL, cfg.K8sCAFile)
	if err != nil {
		return err
	}
	authz := k8s.NewAuthorizer(clients)
	kube := k8s.NewService(clients, authz, cfg.Namespaces).WithStreamClients(streamClients)

	router := ui.NewRouter(store)
	screens.Register(router)
	core := &bot.Core{
		Auth: authSvc, Prefs: store, Router: router, Cluster: kube, Authz: authz,
		LogTail: cfg.LogTailDefault, LogFileMax: cfg.LogFileMaxBytes, Log: log,
	}
	live := logstream.NewManager(cfg.LiveMaxStreams, cfg.LiveInterval, cfg.LiveMaxDuration, logstream.RealClock{})
	b, err := bot.New(cfg.TeleToken, core, live, kube, log)
	if err != nil {
		return err
	}

	go func() {
		<-ctx.Done()
		b.Stop()
	}()
	log.Info("kbot ready", "allowed_users", len(cfg.AllowedIDs))
	b.Run()
	return nil
}

func init() {
	// optional local .env; in a cluster everything comes from the environment
	_ = godotenv.Load()
	rootCmd.AddCommand(kbotCmd)
}
