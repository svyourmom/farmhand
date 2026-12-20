package fastfarm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// Registrar registers and heartbeats a plugin manifest.
type Registrar struct {
	BaseURL     string
	CallbackURL string
	Version     string
	Client      *http.Client
	Logger      *log.Logger
	// Interval is the heartbeat interval. It defaults to the contract's 30
	// seconds and is configurable to keep retry behavior testable.
	Interval time.Duration
}

// Register sends one registration request. Response bodies are not logged,
// since FastFarm errors are not needed for diagnostics and may contain data.
func (r *Registrar) Register(ctx context.Context) error {
	if r.BaseURL == "" {
		return fmt.Errorf("FASTFARM_URL is not configured")
	}
	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	payload, err := json.Marshal(NewManifest(r.Version, r.CallbackURL))
	if err != nil {
		return fmt.Errorf("encode registration manifest: %w", err)
	}
	endpoint := strings.TrimRight(r.BaseURL, "/") + "/api/v1/plugins/register"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create registration request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("register with FastFarm: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("FastFarm registration returned %s", resp.Status)
	}
	return nil
}

// Run registers immediately and then every 30 seconds until cancellation.
// Registration errors are logged and do not stop later heartbeats.
func (r *Registrar) Run(ctx context.Context) {
	if r.BaseURL == "" {
		return
	}
	logger := r.Logger
	if logger == nil {
		logger = log.Default()
	}
	register := func() {
		requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := r.Register(requestCtx); err != nil {
			logger.Printf("FastFarm registration failed: %v", err)
		}
	}
	register()
	interval := r.Interval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			register()
		}
	}
}
