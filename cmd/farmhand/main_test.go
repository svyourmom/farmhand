package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpAndVersion(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"version"}} {
		var stdout, stderr bytes.Buffer
		if err := run(context.Background(), args, strings.NewReader(""), &stdout, &stderr); err != nil {
			t.Fatalf("run(%v): %v", args, err)
		}
		if stdout.Len() == 0 {
			t.Fatalf("run(%v) produced no output", args)
		}
	}
}

func TestRegisterUsesBuildVersion(t *testing.T) {
	oldVersion := version
	version = "9.8.7"
	defer func() { version = oldVersion }()

	var received struct {
		Version string `json:"version"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/plugins/register" {
			t.Errorf("unexpected registration path %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("FASTFARM_URL", server.URL)
	t.Setenv("PLUGIN_CALLBACK_URL", "http://127.0.0.1:8081")
	t.Setenv("FARMHAND_VERSION", "")

	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), []string{"register"}, strings.NewReader(""), &stdout, &stderr); err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if received.Version != "9.8.7" {
		t.Fatalf("registered version %q, want build version 9.8.7", received.Version)
	}
}

func TestProfileValidatesArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{"profile", "--node-id", "node-1"}, strings.NewReader(""), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "--host") {
		t.Fatalf("expected required argument error, got %v", err)
	}
}

func TestProfileCommandWithFakeIPMITool(t *testing.T) {
	directory := t.TempDir()
	executable := filepath.Join(directory, "ipmitool")
	script := `#!/bin/sh
case "$*" in
  *" sensor list"*) printf 'Name | Reading | Units | Event\\nCPU | 40 | degrees C | ok\\n' ;;
  *" chassis status"*) printf 'Chassis Power is on\\n' ;;
  *" sel list"*) printf 'No entries found\\n' ;;
  *) printf 'Firmware Revision : 1.0\\nProduct Manufacturer : Example\\n' ;;
esac
`
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IPMITOOL_BIN", executable)
	t.Setenv("IPMI_TIMEOUT", "1s")
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{"profile", "--node-id", "node-1", "--host", "192.0.2.1", "--username", "admin", "--password-stdin"}, strings.NewReader("supersecret\n"), &stdout, &stderr)
	if err != nil {
		t.Fatalf("profile command failed: %v (stderr %s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"node_id":"node-1"`) || !strings.Contains(stdout.String(), `"health":"ok"`) {
		t.Fatalf("unexpected profile output: %s", stdout.String())
	}
	if strings.Contains(stdout.String(), "supersecret") || strings.Contains(stdout.String(), "admin") {
		t.Fatal("CLI profile exposed credentials")
	}
}

func TestProfileRequiresOnePasswordSource(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{"profile", "--node-id", "node-1", "--host", "192.0.2.1", "--username", "admin", "--password", "one", "--password-stdin"}, strings.NewReader("two"), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("expected password source error, got %v", err)
	}
}
