// Package fastfarm implements the FastFarm plugin registration contract.
package fastfarm

import (
	"fmt"
	"net/url"
	"strings"
)

const PluginName = "farmhand"

// Capability describes one FastFarm action button.
type Capability struct {
	ID           string   `json:"id"`
	Label        string   `json:"label"`
	Scope        string   `json:"scope"`
	Confirm      bool     `json:"confirm"`
	Danger       bool     `json:"danger"`
	RequiresTags []string `json:"requires_tags"`
}

// Manifest is the registration payload expected by FastFarm.
type Manifest struct {
	Name          string       `json:"name"`
	Version       string       `json:"version"`
	CallbackURL   string       `json:"callback_url"`
	NeedsBMCCreds bool         `json:"needs_bmc_creds"`
	Capabilities  []Capability `json:"capabilities"`
	Hooks         []string     `json:"hooks"`
}

// NewManifest returns the normative Farmhand capability manifest.
func NewManifest(version, callbackURL string) Manifest {
	capabilities := []Capability{
		{ID: "node.profile", Label: "Profile node health", Scope: "node", Confirm: false, Danger: false, RequiresTags: []string{}},
		{ID: "power.reboot", Label: "Reboot node", Scope: "node", Confirm: true, Danger: true, RequiresTags: []string{}},
		{ID: "power.poweroff", Label: "Power off node", Scope: "node", Confirm: true, Danger: true, RequiresTags: []string{}},
		{ID: "power.poweron", Label: "Power on node", Scope: "node", Confirm: false, Danger: false, RequiresTags: []string{}},
		{ID: "image.mount", Label: "Mount remote image", Scope: "node", Confirm: true, Danger: false, RequiresTags: []string{}},
		{ID: "image.unmount", Label: "Unmount remote image", Scope: "node", Confirm: false, Danger: false, RequiresTags: []string{}},
		{ID: "boot.pxe_once", Label: "PXE boot once", Scope: "node", Confirm: true, Danger: false, RequiresTags: []string{}},
	}
	return Manifest{
		Name: PluginName, Version: version, CallbackURL: callbackURL,
		NeedsBMCCreds: true, Capabilities: capabilities,
		Hooks: []string{"node.discovered", "node.updated", "node.online", "node.offline"},
	}
}

// ValidateCallbackURL enforces the callback URL rules used by the contract.
func ValidateCallbackURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("callback URL must be HTTP(S), absolute, and have no trailing slash")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if parsed.Hostname() == "" || (scheme != "http" && scheme != "https") || strings.HasSuffix(parsed.Path, "/") {
		return fmt.Errorf("callback URL must be HTTP(S), absolute, and have no trailing slash")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("callback URL must not contain user information, a query, or a fragment")
	}
	return nil
}
