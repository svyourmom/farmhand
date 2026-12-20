// Command farmhand provides the Farmhand CLI and companion HTTP service.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/svyourmom/farmhand/internal/api"
	"github.com/svyourmom/farmhand/internal/config"
	"github.com/svyourmom/farmhand/internal/fastfarm"
	"github.com/svyourmom/farmhand/internal/ipmi"
	"github.com/svyourmom/farmhand/internal/model"
	"github.com/svyourmom/farmhand/internal/store"
)

var (
	version = "0.1.0"
	commit  = "unknown"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "farmhand: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		if len(args) != 0 && len(args) != 1 {
			printUsage(stderr)
			return fmt.Errorf("help does not accept arguments")
		}
		printUsage(stdout)
		return nil
	}
	if args[0] == "version" {
		if len(args) != 1 {
			printUsage(stderr)
			return fmt.Errorf("version does not accept arguments")
		}
		fmt.Fprintf(stdout, "farmhand %s (%s)\n", version, commit)
		return nil
	}

	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	// The linker may supply a release version. An explicit environment setting
	// still takes precedence for local development and deployments.
	if strings.TrimSpace(os.Getenv("FARMHAND_VERSION")) == "" {
		cfg.Version = version
	}
	switch args[0] {
	case "profile":
		return runProfile(ctx, args[1:], cfg, stdin, stdout, stderr)
	case "dashboard":
		return runHTTP(ctx, args[1:], cfg, false, stdout, stderr)
	case "serve":
		return runHTTP(ctx, args[1:], cfg, true, stdout, stderr)
	case "register":
		if len(args) != 1 {
			printUsage(stderr)
			return fmt.Errorf("register does not accept arguments")
		}
		return runRegister(ctx, cfg, stdout)
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runProfile(ctx context.Context, args []string, cfg config.Config, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("profile", flag.ContinueOnError)
	flags.SetOutput(stderr)
	nodeID := flags.String("node-id", "", "FastFarm node identifier")
	hostname := flags.String("hostname", "", "optional node hostname")
	host := flags.String("host", "", "BMC IP address or hostname")
	username := flags.String("username", "", "BMC username")
	password := flags.String("password", "", "BMC password (stdin is preferred)")
	passwordStdin := flags.Bool("password-stdin", false, "read BMC password from stdin")
	jsonOutput := flags.Bool("json", true, "emit JSON (the default)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("profile does not accept positional arguments")
	}
	_ = jsonOutput // JSON is intentionally the stable output format.
	if strings.TrimSpace(*nodeID) == "" || strings.TrimSpace(*host) == "" || strings.TrimSpace(*username) == "" {
		return fmt.Errorf("profile requires --node-id, --host, and --username")
	}
	if (*password == "") == !*passwordStdin {
		return fmt.Errorf("provide exactly one of --password or --password-stdin")
	}
	secret := *password
	if *passwordStdin {
		value, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			return fmt.Errorf("read password from stdin: %w", err)
		}
		secret = strings.TrimRight(string(value), "\r\n")
	}
	if secret == "" {
		return fmt.Errorf("BMC password must not be empty")
	}
	node := model.NodeContext{
		NodeID: *nodeID, Hostname: *hostname,
		BMC:   &model.BMC{IP: *host, Username: *username, Password: secret},
		Extra: map[string]any{},
	}
	executor := ipmi.NewIPMITOOL(cfg.IPMIToolPath, cfg.IPMITimeout)
	profile, profileErr := executor.Profile(ctx, node)
	profile = api.SanitizeProfile(profile, node)
	if err := json.NewEncoder(stdout).Encode(profile); err != nil {
		return fmt.Errorf("write profile: %w", err)
	}
	if profileErr != nil {
		return fmt.Errorf("profile collection failed: %s", redactCLIError(profileErr.Error(), node))
	}
	return nil
}

func runHTTP(ctx context.Context, args []string, cfg config.Config, register bool, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("http", flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", cfg.Listen, "HTTP listen address")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("HTTP command does not accept positional arguments")
	}
	if *listen == "" {
		return fmt.Errorf("listen address must not be empty")
	}
	cfg.Listen = *listen
	logger := log.New(stderr, "", log.LstdFlags)
	executor := ipmi.NewIPMITOOL(cfg.IPMIToolPath, cfg.IPMITimeout)
	server := api.NewServer(store.New(), executor, logger)
	httpServer := &http.Server{
		Addr: cfg.Listen, Handler: server.Handler(), ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout: 60 * time.Second,
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if register && cfg.FastFarmURL != "" {
		registrar := &fastfarm.Registrar{
			BaseURL: cfg.FastFarmURL, CallbackURL: cfg.CallbackURL, Version: cfg.Version,
			Client: &http.Client{Timeout: 10 * time.Second}, Logger: logger,
		}
		go registrar.Run(runCtx)
		fmt.Fprintf(stdout, "Farmhand listening on %s; FastFarm registration enabled\n", cfg.Listen)
	} else {
		fmt.Fprintf(stdout, "Farmhand listening on %s; FastFarm registration disabled\n", cfg.Listen)
	}

	errCh := make(chan error, 1)
	go func() { errCh <- httpServer.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = httpServer.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("HTTP server: %w", err)
	}
}

func runRegister(ctx context.Context, cfg config.Config, stdout io.Writer) error {
	if cfg.FastFarmURL == "" {
		return fmt.Errorf("register requires FASTFARM_URL")
	}
	registrar := &fastfarm.Registrar{BaseURL: cfg.FastFarmURL, CallbackURL: cfg.CallbackURL, Version: cfg.Version}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := registrar.Register(requestCtx); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Farmhand registered with FastFarm")
	return nil
}

func redactCLIError(message string, node model.NodeContext) string {
	if node.BMC != nil {
		for _, value := range []string{node.BMC.Password, node.BMC.Username} {
			if value != "" {
				message = strings.ReplaceAll(message, value, "[REDACTED]")
			}
		}
	}
	return message
}

func printUsage(writer io.Writer) {
	fmt.Fprintln(writer, `Farmhand IPMI companion for FastFarm

Usage:
  farmhand profile --node-id NODE --host HOST --username USER (--password PASSWORD | --password-stdin) [--json]
  farmhand dashboard [--listen ADDRESS]
  farmhand serve [--listen ADDRESS]
  farmhand register
  farmhand version
  farmhand help

Environment:
  FASTFARM_URL, PLUGIN_CALLBACK_URL, FARMHAND_LISTEN, FARMHAND_VERSION, IPMI_TIMEOUT, IPMITOOL_BIN`)
}
