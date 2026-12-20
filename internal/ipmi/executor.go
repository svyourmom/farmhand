// Package ipmi implements Farmhand's IPMI operations through ipmitool.
package ipmi

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/svyourmom/farmhand/internal/health"
	"github.com/svyourmom/farmhand/internal/model"
)

// Executor is the hardware boundary used by the API and CLI.
type Executor interface {
	Profile(ctx context.Context, node model.NodeContext) (model.Profile, error)
	Execute(ctx context.Context, node model.NodeContext, action string, extra map[string]any) error
}

// Runner abstracts process execution for tests.
type Runner interface {
	Run(ctx context.Context, executable string, args ...string) (string, error)
}

// ExecRunner executes ipmitool without a shell.
type ExecRunner struct{}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, executable string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, executable, args...)
	output, err := command.CombinedOutput()
	return string(output), err
}

// IPMITOOL executes LANplus IPMI commands. Path and Timeout are configurable
// to support different container and test environments.
type IPMITOOL struct {
	Path    string
	Timeout time.Duration
	Runner  Runner
}

// NewIPMITOOL creates an ipmitool-backed executor.
func NewIPMITOOL(path string, timeout time.Duration) *IPMITOOL {
	if path == "" {
		path = "ipmitool"
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &IPMITOOL{Path: path, Timeout: timeout, Runner: ExecRunner{}}
}

// Profile collects BMC inventory, chassis state, sensors, and the SEL. Optional
// commands are allowed to fail; the resulting profile records the issue.
func (e *IPMITOOL) Profile(ctx context.Context, node model.NodeContext) (model.Profile, error) {
	profile := model.Profile{
		NodeID: node.NodeID, Hostname: node.Hostname, BMCIP: bmcIP(node),
		CollectedAt: time.Now().UTC(), Sensors: []model.Sensor{}, Events: []model.Event{},
		Health: model.HealthUnknown, Detail: "Profile collection failed",
	}
	if err := validateNode(node); err != nil {
		return profile, err
	}

	commands := []struct {
		name string
		args []string
	}{
		{name: "lan print", args: []string{"lan", "print"}},
		{name: "mc info", args: []string{"mc", "info"}},
		{name: "chassis status", args: []string{"chassis", "status"}},
		{name: "sensor list", args: []string{"sensor", "list"}},
		{name: "sel list", args: []string{"sel", "list"}},
		{name: "fru print", args: []string{"fru", "print"}},
	}
	// Probe concurrently so six slow optional commands cannot exceed the
	// FastFarm action proxy's 30-second timeout. Results are consumed in a
	// deterministic order after all probes finish.
	type result struct {
		output string
		err    error
	}
	results := make([]result, len(commands))
	var wg sync.WaitGroup
	for i, command := range commands {
		wg.Add(1)
		go func(index int, command []string) {
			defer wg.Done()
			results[index].output, results[index].err = e.run(ctx, node.BMC, command, "")
		}(i, command.args)
	}
	wg.Wait()

	successes := 0
	var firstErr error
	for i, command := range commands {
		output, err := results[i].output, results[i].err
		if err != nil {
			profile.Issues = append(profile.Issues, command.name+" unavailable")
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		successes++
		output = redact(output, node.BMC.Password, node.BMC.Username)
		switch command.name {
		case "lan print":
			// The LAN address is authoritative from NodeContext; other LAN
			// fields are not needed for the dashboard.
		case "mc info":
			profile.BMC.Firmware = parseFirmware(output)
		case "chassis status":
			profile.PowerState = parsePowerState(output)
		case "sensor list":
			profile.Sensors = parseSensors(output)
		case "sel list":
			profile.Events = parseEvents(output)
		case "fru print":
			profile.BMC.Manufacturer, profile.BMC.Model = parseFRU(output)
		}
	}
	profile.Reachable = successes > 0
	profile.Health = health.Calculate(profile)
	if !profile.Reachable {
		if firstErr == nil {
			firstErr = fmt.Errorf("no IPMI profile commands succeeded")
		}
		return profile, firstErr
	}
	if firstErr != nil {
		// A reachable BMC with an unavailable optional probe is still useful.
		// Keep the degraded profile and report it as a successful collection;
		// the issues and detail fields explain what is missing.
		profile.Detail = "Profile partially collected; some IPMI data is unavailable"
		return profile, nil
	}
	profile.Detail = "Profile collected successfully"
	return profile, nil
}

// Execute performs a power, virtual-media, or PXE action. The action string is
// checked here as well as by the HTTP router, keeping this boundary safe for
// other callers.
func (e *IPMITOOL) Execute(ctx context.Context, node model.NodeContext, action string, extra map[string]any) error {
	if err := validateNode(node); err != nil {
		return err
	}
	var commands [][]string
	var sensitive []string
	switch action {
	case "power.reboot":
		commands = [][]string{{"chassis", "power", "reset"}}
	case "power.poweroff":
		commands = [][]string{{"chassis", "power", "off"}}
	case "power.poweron":
		commands = [][]string{{"chassis", "power", "on"}}
	case "image.mount":
		rawURL, ok := extra["url"].(string)
		if !ok || rawURL == "" {
			return fmt.Errorf("image.mount requires extra.url")
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Hostname() == "" {
			return fmt.Errorf("image.mount extra.url must be an absolute HTTP(S) URL")
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme != "http" && scheme != "https" {
			return fmt.Errorf("image.mount extra.url must be an absolute HTTP(S) URL")
		}
		name, _ := extra["name"].(string)
		if name == "" {
			name = path.Base(parsed.Path)
		}
		if name == "" || name == "." || name == "/" {
			name = "farmhand.iso"
		}
		sensitive = []string{rawURL}
		if parsed.User != nil {
			sensitive = append(sensitive, parsed.User.Username())
			if password, ok := parsed.User.Password(); ok {
				sensitive = append(sensitive, password)
			}
		}
		commands = [][]string{{"virtualmedia", "mount", "name=" + name, "url=" + rawURL}}
	case "image.unmount":
		name, _ := extra["name"].(string)
		command := []string{"virtualmedia", "unmount"}
		if name != "" {
			command = append(command, "name="+name)
		}
		commands = [][]string{command}
	case "boot.pxe_once":
		commands = [][]string{{"chassis", "bootdev", "pxe", "options=efiboot"}, {"chassis", "power", "reset"}}
	default:
		return fmt.Errorf("unsupported IPMI action %q", action)
	}
	for _, command := range commands {
		if _, err := e.run(ctx, node.BMC, command, sensitive...); err != nil {
			return err
		}
	}
	return nil
}

func (e *IPMITOOL) run(ctx context.Context, bmc *model.BMC, command []string, sensitive ...string) (string, error) {
	path := e.Path
	if path == "" {
		path = "ipmitool"
	}
	args := []string{"-I", "lanplus", "-H", bmc.IP, "-U", bmc.Username, "-P", bmc.Password}
	args = append(args, command...)
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	runner := e.Runner
	if runner == nil {
		runner = ExecRunner{}
	}
	output, err := runner.Run(runCtx, path, args...)
	if err == nil {
		return output, nil
	}
	if runCtx.Err() != nil {
		return "", fmt.Errorf("IPMI command timed out")
	}
	message := strings.TrimSpace(output)
	if message == "" {
		message = err.Error()
	}
	message = redact(message, append([]string{bmc.Password, bmc.Username}, sensitive...)...)
	return "", fmt.Errorf("IPMI command failed: %s", message)
}

func validateNode(node model.NodeContext) error {
	if node.BMC == nil || strings.TrimSpace(node.BMC.IP) == "" || strings.TrimSpace(node.BMC.Username) == "" || node.BMC.Password == "" {
		return fmt.Errorf("BMC ip, username, and password are required")
	}
	return nil
}

func bmcIP(node model.NodeContext) string {
	if node.BMC == nil {
		return ""
	}
	return node.BMC.IP
}

func redact(message string, values ...string) string {
	for _, value := range values {
		if value != "" {
			message = strings.ReplaceAll(message, value, "[REDACTED]")
		}
	}
	return message
}
