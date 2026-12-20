package fastfarm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestManifestContract(t *testing.T) {
	manifest := NewManifest("1.2.3", "http://127.0.0.1:8081")
	if manifest.Name != "farmhand" || manifest.Version != "1.2.3" || !manifest.NeedsBMCCreds {
		t.Fatalf("unexpected manifest identity: %+v", manifest)
	}
	if len(manifest.Capabilities) != 7 || len(manifest.Hooks) != 4 {
		t.Fatalf("unexpected manifest sizes: %+v", manifest)
	}
	seen := make(map[string]bool)
	for _, capability := range manifest.Capabilities {
		seen[capability.ID] = true
		if capability.Scope != "node" || capability.RequiresTags == nil {
			t.Errorf("invalid capability %+v", capability)
		}
	}
	for _, id := range []string{"node.profile", "power.reboot", "power.poweroff", "power.poweron", "image.mount", "image.unmount", "boot.pxe_once"} {
		if !seen[id] {
			t.Errorf("missing capability %s", id)
		}
	}
	payload, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "password") {
		t.Fatal("manifest unexpectedly contains a password field")
	}
}

func TestValidateCallbackURL(t *testing.T) {
	for _, valid := range []string{"http://127.0.0.1:8081", "https://farmhand.example.com"} {
		if err := ValidateCallbackURL(valid); err != nil {
			t.Errorf("valid URL %q rejected: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "ftp://example.com", "http://example.com/", "example.com", "http://user:pass@example.com", "http://example.com/?query=value"} {
		if err := ValidateCallbackURL(invalid); err == nil {
			t.Errorf("invalid URL %q accepted", invalid)
		}
	}
}
