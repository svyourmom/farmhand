// Package config loads Farmhand's environment-based configuration.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// Config contains process configuration. BMC credentials are deliberately not
// part of Config.
type Config struct {
	Listen       string
	FastFarmURL  string
	CallbackURL  string
	Version      string
	IPMITimeout  time.Duration
	IPMIToolPath string
}

// FromEnv reads configuration and validates URLs and durations.
func FromEnv() (Config, error) {
	cfg := Config{
		Listen:       envOr("FARMHAND_LISTEN", "0.0.0.0:8081"),
		FastFarmURL:  strings.TrimSpace(os.Getenv("FASTFARM_URL")),
		CallbackURL:  envOr("PLUGIN_CALLBACK_URL", "http://127.0.0.1:8081"),
		Version:      envOr("FARMHAND_VERSION", "0.1.0"),
		IPMIToolPath: envOr("IPMITOOL_BIN", "ipmitool"),
	}

	timeout := envOr("IPMI_TIMEOUT", "15s")
	parsed, err := time.ParseDuration(timeout)
	if err != nil || parsed <= 0 {
		return Config{}, fmt.Errorf("IPMI_TIMEOUT must be a positive duration")
	}
	cfg.IPMITimeout = parsed

	if cfg.FastFarmURL != "" {
		if err := validateHTTPURL(cfg.FastFarmURL, false); err != nil {
			return Config{}, fmt.Errorf("FASTFARM_URL: %w", err)
		}
	}
	if err := validateHTTPURL(cfg.CallbackURL, true); err != nil {
		return Config{}, fmt.Errorf("PLUGIN_CALLBACK_URL: %w", err)
	}
	if cfg.Listen == "" || cfg.IPMIToolPath == "" || cfg.Version == "" {
		return Config{}, fmt.Errorf("listen address, IPMITOOL_BIN, and FARMHAND_VERSION must not be empty")
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func validateHTTPURL(raw string, noTrailingSlash bool) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("must be an absolute HTTP(S) URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if parsed.Hostname() == "" || (scheme != "http" && scheme != "https") {
		return fmt.Errorf("must be an absolute HTTP(S) URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("must not contain user information, a query, or a fragment")
	}
	if noTrailingSlash && strings.HasSuffix(parsed.Path, "/") {
		return fmt.Errorf("must not have a trailing slash")
	}
	return nil
}
