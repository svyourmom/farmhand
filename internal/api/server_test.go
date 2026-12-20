package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/svyourmom/farmhand/internal/model"
	"github.com/svyourmom/farmhand/internal/store"
)

type fakeExecutor struct {
	mu         sync.Mutex
	profile    model.Profile
	profileErr error
	executeErr error
	action     string
	extra      map[string]any
}

func (f *fakeExecutor) Profile(ctx context.Context, node model.NodeContext) (model.Profile, error) {
	profile := f.profile
	if profile.NodeID == "" {
		profile.NodeID = node.NodeID
	}
	if profile.BMCIP == "" && node.BMC != nil {
		profile.BMCIP = node.BMC.IP
	}
	if profile.CollectedAt.IsZero() {
		profile.CollectedAt = time.Now().UTC()
	}
	if profile.Sensors == nil {
		profile.Sensors = []model.Sensor{}
	}
	if profile.Events == nil {
		profile.Events = []model.Event{}
	}
	return profile, f.profileErr
}

func (f *fakeExecutor) Execute(ctx context.Context, node model.NodeContext, action string, extra map[string]any) error {
	f.mu.Lock()
	f.action, f.extra = action, extra
	f.mu.Unlock()
	return f.executeErr
}

func testContext() model.NodeContext {
	return model.NodeContext{NodeID: "node-1", Hostname: "gpu-01", BMC: &model.BMC{IP: "192.0.2.10", Username: "admin", Password: "supersecret"}, Extra: map[string]any{}}
}

func performRequest(handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body == nil {
		reader = strings.NewReader("")
	} else {
		encoded, _ := json.Marshal(body)
		reader = strings.NewReader(string(encoded))
	}
	request := httptest.NewRequest(method, path, reader)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestHealthReadinessAndAssets(t *testing.T) {
	server := NewServer(store.New(), &fakeExecutor{}, nil)
	handler := server.Handler()
	for _, path := range []string{"/healthz", "/readyz"} {
		response := performRequest(handler, http.MethodGet, path, nil)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"ok"`) {
			t.Errorf("%s returned %d: %s", path, response.Code, response.Body.String())
		}
	}
	for _, path := range []string{"/", "/docs/", "/docs/usage.md", "/docs/technical-contract.md", "/assets/app.js"} {
		response := performRequest(handler, http.MethodGet, path, nil)
		if response.Code != http.StatusOK {
			t.Errorf("%s returned %d", path, response.Code)
		}
	}
}

func TestNormalizeNode(t *testing.T) {
	node := testContext()
	node.NodeID = "  "
	node.MAC = " aa:bb:cc:dd:ee:ff "
	node.BMC.IP = " 192.0.2.10 "
	node.BMC.Username = " admin "
	normalizeNode(&node)
	if node.NodeID != "aa:bb:cc:dd:ee:ff" || node.BMC.IP != "192.0.2.10" || node.BMC.Username != "admin" {
		t.Fatalf("node was not normalized: %+v", node)
	}
}

func TestDecodeNodeRejectsUnknownFields(t *testing.T) {
	handler := NewServer(store.New(), &fakeExecutor{}, nil).Handler()
	bodies := []string{
		`{"node_id":"node-1","unknown":true,"bmc":{"ip":"192.0.2.10","username":"admin","password":"supersecret"}}`,
		`{"node_id":"node-1","bmc":{"ip":"192.0.2.10","username":"admin","password":"supersecret","unknown":true}}`,
	}
	for _, body := range bodies {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/profile", strings.NewReader(body))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("unknown field returned %d: %s", response.Code, response.Body.String())
		}
	}
}

func TestProfileAndListDoNotExposeCredentials(t *testing.T) {
	profiles := store.New()
	executor := &fakeExecutor{profile: model.Profile{Health: model.HealthOK, Reachable: true, PowerState: "on", Detail: "ok"}}
	handler := NewServer(profiles, executor, nil).Handler()
	response := performRequest(handler, http.MethodPost, "/api/v1/nodes/profile", testContext())
	if response.Code != http.StatusOK {
		t.Fatalf("profile returned %d: %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "supersecret") || strings.Contains(response.Body.String(), "admin") {
		t.Fatal("profile response exposed credentials")
	}
	response = performRequest(handler, http.MethodGet, "/api/v1/nodes", nil)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "supersecret") {
		t.Fatalf("node list exposed credentials or failed: %d %s", response.Code, response.Body.String())
	}
}

func TestProfileSanitizesExecutorOutput(t *testing.T) {
	executor := &fakeExecutor{profile: model.Profile{
		Health: model.HealthOK, Reachable: true, Detail: "failed supersecret",
		BMC:     model.BMCInfo{Manufacturer: "supersecret"},
		Sensors: []model.Sensor{{Name: "admin", Reading: "supersecret", Status: "ok"}},
	}}
	profiles := store.New()
	handler := NewServer(profiles, executor, nil).Handler()
	response := performRequest(handler, http.MethodPost, "/api/v1/nodes/profile", testContext())
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "supersecret") || strings.Contains(response.Body.String(), "admin") {
		t.Fatalf("profile response exposed credentials: %d %s", response.Code, response.Body.String())
	}
	listed := performRequest(handler, http.MethodGet, "/api/v1/nodes", nil)
	if strings.Contains(listed.Body.String(), "supersecret") || strings.Contains(listed.Body.String(), "admin") {
		t.Fatalf("cached profile exposed credentials: %s", listed.Body.String())
	}
}

func TestProfileFailureReturnsUnknownProfileWithoutSecret(t *testing.T) {
	executor := &fakeExecutor{profile: model.Profile{Health: model.HealthUnknown, Reachable: false}, profileErr: errors.New("failed supersecret")}
	handler := NewServer(store.New(), executor, nil).Handler()
	response := performRequest(handler, http.MethodPost, "/api/v1/nodes/profile", testContext())
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"health":"unknown"`) {
		t.Fatalf("unexpected failure response: %d %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "supersecret") {
		t.Fatal("failure response exposed password")
	}
}

func TestActionDispatchAndValidation(t *testing.T) {
	executor := &fakeExecutor{}
	handler := NewServer(store.New(), executor, nil).Handler()
	for _, action := range []string{"power.reboot", "power.poweroff", "power.poweron", "image.unmount", "boot.pxe_once"} {
		response := performRequest(handler, http.MethodPost, "/actions/"+action, testContext())
		if response.Code != http.StatusOK {
			t.Errorf("%s returned %d: %s", action, response.Code, response.Body.String())
		}
	}
	node := testContext()
	node.Extra["url"] = "https://images.example.com/node.iso"
	response := performRequest(handler, http.MethodPost, "/actions/image.mount", node)
	if response.Code != http.StatusOK {
		t.Fatalf("image.mount returned %d: %s", response.Code, response.Body.String())
	}
	executor.mu.Lock()
	if executor.action != "image.mount" || executor.extra["url"] == "" {
		t.Errorf("action input was not forwarded: %+v", executor)
	}
	executor.mu.Unlock()

	bad := testContext()
	bad.BMC = nil
	if response := performRequest(handler, http.MethodPost, "/actions/power.reboot", bad); response.Code != http.StatusBadRequest {
		t.Errorf("missing BMC returned %d", response.Code)
	}
	if response := performRequest(handler, http.MethodPost, "/actions/not-real", testContext()); response.Code != http.StatusNotFound {
		t.Errorf("unknown action returned %d", response.Code)
	}
	badURL := testContext()
	badURL.Extra["url"] = "file:///tmp/node.iso"
	if response := performRequest(handler, http.MethodPost, "/actions/image.mount", badURL); response.Code != http.StatusBadRequest {
		t.Errorf("bad image URL returned %d", response.Code)
	}
}

func TestNodeProfileAction(t *testing.T) {
	executor := &fakeExecutor{profile: model.Profile{Health: model.HealthOK, Reachable: true, Detail: "ok"}}
	handler := NewServer(store.New(), executor, nil).Handler()
	response := performRequest(handler, http.MethodPost, "/actions/node.profile", testContext())
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"profile"`) {
		t.Fatalf("node.profile returned %d: %s", response.Code, response.Body.String())
	}
}

func TestActionErrorIsRedacted(t *testing.T) {
	executor := &fakeExecutor{executeErr: errors.New("BMC rejected supersecret")}
	handler := NewServer(store.New(), executor, nil).Handler()
	response := performRequest(handler, http.MethodPost, "/actions/power.reboot", testContext())
	if response.Code != http.StatusBadGateway || strings.Contains(response.Body.String(), "supersecret") {
		t.Fatalf("error response was not redacted: %d %s", response.Code, response.Body.String())
	}
}

func TestOfflineHookMarksProfile(t *testing.T) {
	profiles := store.New()
	profiles.Put(model.Profile{NodeID: "node-1", Reachable: true, Health: model.HealthOK, CollectedAt: time.Now()})
	handler := NewServer(profiles, &fakeExecutor{}, nil).Handler()
	response := performRequest(handler, http.MethodPost, "/hooks/node.offline", testContext())
	if response.Code != http.StatusOK {
		t.Fatalf("hook returned %d: %s", response.Code, response.Body.String())
	}
	listed := profiles.List()
	if len(listed) != 1 || listed[0].Reachable || listed[0].Health != model.HealthUnknown {
		t.Fatalf("offline hook did not update profile: %+v", listed)
	}
}
