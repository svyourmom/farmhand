package ipmi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/svyourmom/farmhand/internal/model"
)

type runnerFunc func(context.Context, string, ...string) (string, error)

func (f runnerFunc) Run(ctx context.Context, executable string, args ...string) (string, error) {
	return f(ctx, executable, args...)
}

func testNode() model.NodeContext {
	return model.NodeContext{NodeID: "node-1", Hostname: "gpu-01", BMC: &model.BMC{IP: "192.0.2.10", Username: "admin", Password: "supersecret"}, Extra: map[string]any{}}
}

func TestProfileParsesAndClassifies(t *testing.T) {
	var mu sync.Mutex
	var calls int
	executor := &IPMITOOL{Path: "ipmitool", Timeout: time.Second, Runner: runnerFunc(func(ctx context.Context, executable string, args ...string) (string, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		command := strings.Join(args, " ")
		switch {
		case strings.Contains(command, " lan print"):
			return "IP Address : 192.0.2.10\n", nil
		case strings.Contains(command, " mc info"):
			return "Firmware Revision : 7.00.00.00\n", nil
		case strings.Contains(command, " chassis status"):
			return "Chassis Power is on\n", nil
		case strings.Contains(command, " sensor list"):
			return "Name | Reading | Units | Event\nCPU Temperature | 45 | degrees C | ok\nFan 1 | 0 | RPM | critical\n", nil
		case strings.Contains(command, " sel list"):
			return "No entries found\n", nil
		case strings.Contains(command, " fru print"):
			return "Product Manufacturer : Example Corp\nProduct Name : Compute Node\n", nil
		default:
			return "", errors.New("unexpected command")
		}
	})}
	profile, err := executor.Profile(context.Background(), testNode())
	if err != nil {
		t.Fatal(err)
	}
	if !profile.Reachable || profile.Health != model.HealthCritical || profile.PowerState != "on" {
		t.Fatalf("unexpected profile: %+v", profile)
	}
	if profile.BMC.Firmware != "7.00.00.00" || profile.BMC.Manufacturer != "Example Corp" || len(profile.Sensors) != 2 {
		t.Fatalf("profile was not parsed: %+v", profile)
	}
	if calls != 6 {
		t.Fatalf("got %d IPMI calls, want 6", calls)
	}
	encoded, _ := json.Marshal(profile)
	if strings.Contains(string(encoded), "supersecret") || strings.Contains(string(encoded), "admin") {
		t.Fatal("profile exposed credentials")
	}
}

func TestProfilePartialCollection(t *testing.T) {
	executor := &IPMITOOL{Timeout: time.Second, Runner: runnerFunc(func(ctx context.Context, executable string, args ...string) (string, error) {
		command := strings.Join(args, " ")
		if strings.Contains(command, " mc info") {
			return "", errors.New("unsupported")
		}
		if strings.Contains(command, " chassis status") {
			return "Chassis Power is off\n", nil
		}
		if strings.Contains(command, " sensor list") {
			return "CPU | 40 | degrees C | ok\n", nil
		}
		return "", nil
	})}
	profile, err := executor.Profile(context.Background(), testNode())
	if err != nil || profile.Health != model.HealthDegraded || !profile.Reachable {
		t.Fatalf("expected non-fatal partial degraded profile, got %+v, %v", profile, err)
	}
	if !strings.Contains(profile.Detail, "partially collected") || len(profile.Issues) == 0 {
		t.Fatalf("partial profile did not describe missing data: %+v", profile)
	}
}

func TestExecuteActions(t *testing.T) {
	tests := []struct {
		action string
		extra  map[string]any
		want   string
	}{
		{action: "power.reboot", want: "chassis power reset"},
		{action: "power.poweroff", want: "chassis power off"},
		{action: "power.poweron", want: "chassis power on"},
		{action: "image.mount", extra: map[string]any{"url": "http://images.example.com/node.iso"}, want: "virtualmedia mount"},
		{action: "image.unmount", want: "virtualmedia unmount"},
		{action: "boot.pxe_once", want: "chassis bootdev pxe"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			var commands []string
			executor := &IPMITOOL{Timeout: time.Second, Runner: runnerFunc(func(ctx context.Context, executable string, args ...string) (string, error) {
				commands = append(commands, strings.Join(args, " "))
				return "", nil
			})}
			if err := executor.Execute(context.Background(), testNode(), test.action, test.extra); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(commands, "\n"), test.want) {
				t.Fatalf("commands %q do not contain %q", commands, test.want)
			}
		})
	}
}

func TestExecuteRejectsBadImageURL(t *testing.T) {
	executor := &IPMITOOL{Timeout: time.Second, Runner: runnerFunc(func(ctx context.Context, executable string, args ...string) (string, error) {
		t.Fatal("runner must not be called for invalid URL")
		return "", nil
	})}
	if err := executor.Execute(context.Background(), testNode(), "image.mount", map[string]any{"url": "file:///tmp/node.iso"}); err == nil {
		t.Fatal("expected invalid URL error")
	}
}

func TestIPMIErrorRedactsPassword(t *testing.T) {
	executor := &IPMITOOL{Timeout: time.Second, Runner: runnerFunc(func(ctx context.Context, executable string, args ...string) (string, error) {
		return "authentication failed for supersecret", errors.New("exit status 1")
	})}
	err := executor.Execute(context.Background(), testNode(), "power.poweron", nil)
	if err == nil || strings.Contains(err.Error(), "supersecret") {
		t.Fatalf("error was not redacted: %v", err)
	}
}
