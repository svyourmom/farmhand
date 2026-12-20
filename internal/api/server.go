// Package api exposes Farmhand's HTTP API, dashboard, and FastFarm callbacks.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	contractdocs "github.com/svyourmom/farmhand/documents/docs"
	"github.com/svyourmom/farmhand/documents/website"
	"github.com/svyourmom/farmhand/internal/ipmi"
	"github.com/svyourmom/farmhand/internal/model"
	"github.com/svyourmom/farmhand/internal/store"
	"github.com/svyourmom/farmhand/web"
)

const maxRequestBody = 1 << 20

// Server contains the dependencies for the HTTP service.
type Server struct {
	profiles  *store.Store
	executor  ipmi.Executor
	logger    *log.Logger
	dashboard fs.FS
	docs      fs.FS
	contract  fs.FS
}

// NewServer creates a server with embedded dashboard and documentation assets.
func NewServer(profiles *store.Store, executor ipmi.Executor, logger *log.Logger) *Server {
	if profiles == nil {
		profiles = store.New()
	}
	if logger == nil {
		logger = log.Default()
	}
	return &Server{
		profiles: profiles, executor: executor, logger: logger,
		dashboard: web.Assets(), docs: website.Assets(), contract: contractdocs.Contract(),
	}
}

// Handler returns the complete HTTP route table.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/readyz", s.handleHealth)
	mux.HandleFunc("/api/v1/nodes", s.handleNodes)
	mux.HandleFunc("/api/v1/nodes/profile", s.handleProfile)
	mux.HandleFunc("/actions/", s.handleAction)
	mux.HandleFunc("/hooks/", s.handleHook)
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(s.dashboard))))
	mux.HandleFunc("/docs/technical-contract.md", s.handleContract)
	mux.Handle("/docs/", http.StripPrefix("/docs/", http.FileServer(http.FS(s.docs))))
	mux.HandleFunc("/", s.handleDashboard)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": s.profiles.List()})
}

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	node, ok := decodeNode(w, r)
	if !ok {
		return
	}
	if !validNodeIdentity(node) || !validBMC(node.BMC) {
		writeError(w, http.StatusBadRequest, "node_id (or mac) and BMC ip, username, and password are required")
		return
	}
	normalizeNode(&node)
	profile, err := s.executor.Profile(r.Context(), node)
	prepareProfile(&profile, node)
	s.profiles.Put(profile)
	if err != nil {
		s.logger.Printf("profile collection for node %s failed: %s", redactDetail(node.NodeID, node), redactDetail(err.Error(), node))
	}
	// A reachable-but-partial or unreachable profile is useful dashboard data.
	// Collection failures are represented by the profile; malformed requests
	// and missing credentials are rejected above.
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/actions/")
	if !knownAction(action) {
		writeError(w, http.StatusNotFound, "unknown capability")
		return
	}
	node, ok := decodeNode(w, r)
	if !ok {
		return
	}
	if !validNodeIdentity(node) || !validBMC(node.BMC) {
		writeError(w, http.StatusBadRequest, "node_id (or mac) and BMC ip, username, and password are required")
		return
	}
	normalizeNode(&node)
	if action == "image.mount" && !validImageURL(node.Extra) {
		writeError(w, http.StatusBadRequest, "image.mount requires extra.url to be an absolute HTTP(S) URL")
		return
	}

	if action == "node.profile" {
		profile, err := s.executor.Profile(r.Context(), node)
		prepareProfile(&profile, node)
		s.profiles.Put(profile)
		if err != nil {
			writeError(w, http.StatusBadGateway, redactDetail(err.Error(), node))
			return
		}
		writeJSON(w, http.StatusOK, model.ActionResult{Status: "ok", Detail: profile.Detail, Profile: &profile})
		return
	}

	if err := s.executor.Execute(r.Context(), node, action, node.Extra); err != nil {
		s.logger.Printf("action %s for node %s failed: %s", action, redactDetail(node.NodeID, node), redactDetail(err.Error(), node))
		writeError(w, http.StatusBadGateway, redactDetail(err.Error(), node))
		return
	}
	writeJSON(w, http.StatusOK, model.ActionResult{Status: "ok", Detail: actionDetail(action)})
}

func (s *Server) handleHook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	event := strings.TrimPrefix(r.URL.Path, "/hooks/")
	if !knownHook(event) {
		writeError(w, http.StatusNotFound, "unknown lifecycle hook")
		return
	}
	node, ok := decodeNode(w, r)
	if !ok {
		return
	}
	normalizeNode(&node)
	if !validNodeIdentity(node) {
		writeError(w, http.StatusBadRequest, "node_id (or mac) is required")
		return
	}
	if event == "node.offline" {
		s.profiles.MarkOffline(node.NodeID)
	} else if validBMC(node.BMC) {
		// FastFarm allows only five seconds for hooks. IPMI work runs in the
		// background and uses a fresh context rather than the request context.
		go s.collectInBackground(node)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) collectInBackground(node model.NodeContext) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	profile, err := s.executor.Profile(ctx, node)
	prepareProfile(&profile, node)
	s.profiles.Put(profile)
	if err != nil {
		s.logger.Printf("background profile collection for node %s failed: %s", redactDetail(node.NodeID, node), redactDetail(err.Error(), node))
	}
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	content, err := fs.ReadFile(s.dashboard, "index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "dashboard asset unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(content)
}

func (s *Server) handleContract(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	content, err := fs.ReadFile(s.contract, "technical-contract.md")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "contract asset unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	_, _ = w.Write(content)
}

func decodeNode(w http.ResponseWriter, r *http.Request) (model.NodeContext, bool) {
	var node model.NodeContext
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&node); err != nil {
		writeError(w, http.StatusBadRequest, "invalid NodeContext JSON")
		return node, false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "request body must contain one JSON object")
		return node, false
	}
	return node, true
}

func validNodeIdentity(node model.NodeContext) bool {
	return strings.TrimSpace(node.NodeID) != "" || strings.TrimSpace(node.MAC) != ""
}

func normalizeNode(node *model.NodeContext) {
	node.NodeID = strings.TrimSpace(node.NodeID)
	node.MAC = strings.TrimSpace(node.MAC)
	if node.NodeID == "" {
		node.NodeID = node.MAC
	}
	if node.BMC != nil {
		node.BMC.IP = strings.TrimSpace(node.BMC.IP)
		node.BMC.Username = strings.TrimSpace(node.BMC.Username)
	}
}

func validBMC(bmc *model.BMC) bool {
	return bmc != nil && strings.TrimSpace(bmc.IP) != "" && strings.TrimSpace(bmc.Username) != "" && bmc.Password != ""
}

func validImageURL(extra map[string]any) bool {
	raw, ok := extra["url"].(string)
	if !ok || raw == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	return scheme == "http" || scheme == "https"
}

func knownAction(action string) bool {
	switch action {
	case "node.profile", "power.reboot", "power.poweroff", "power.poweron", "image.mount", "image.unmount", "boot.pxe_once":
		return true
	default:
		return false
	}
}

func knownHook(event string) bool {
	switch event {
	case "node.discovered", "node.updated", "node.online", "node.offline":
		return true
	default:
		return false
	}
}

func actionDetail(action string) string {
	switch action {
	case "power.reboot":
		return "Node reboot requested"
	case "power.poweroff":
		return "Node power off requested"
	case "power.poweron":
		return "Node power on requested"
	case "image.mount":
		return "Remote image mount requested"
	case "image.unmount":
		return "Virtual media unmount requested"
	case "boot.pxe_once":
		return "One-time PXE boot requested"
	default:
		return "Action completed"
	}
}

func prepareProfile(profile *model.Profile, node model.NodeContext) {
	if profile.NodeID == "" {
		profile.NodeID = node.NodeID
	}
	if profile.Hostname == "" {
		profile.Hostname = node.Hostname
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
	if profile.Health == "" {
		profile.Health = model.HealthUnknown
	}
	if profile.Detail == "" {
		profile.Detail = "Profile collection failed"
	}
	*profile = SanitizeProfile(*profile, node)
}

// SanitizeProfile removes request credentials from every string in a profile.
// It also clones slices so sanitizing a response cannot mutate executor-owned
// data or a previously cached profile.
func SanitizeProfile(profile model.Profile, node model.NodeContext) model.Profile {
	redact := func(value string) string { return redactDetail(value, node) }
	profile.NodeID = redact(profile.NodeID)
	profile.Hostname = redact(profile.Hostname)
	profile.BMCIP = redact(profile.BMCIP)
	profile.PowerState = redact(profile.PowerState)
	profile.BMC.Manufacturer = redact(profile.BMC.Manufacturer)
	profile.BMC.Model = redact(profile.BMC.Model)
	profile.BMC.Firmware = redact(profile.BMC.Firmware)
	profile.Detail = redact(profile.Detail)
	profile.Health = model.Health(redact(string(profile.Health)))
	switch profile.Health {
	case model.HealthUnknown, model.HealthOK, model.HealthDegraded, model.HealthCritical:
	default:
		profile.Health = model.HealthUnknown
	}

	profile.Sensors = append([]model.Sensor{}, profile.Sensors...)
	for i := range profile.Sensors {
		profile.Sensors[i].Name = redact(profile.Sensors[i].Name)
		profile.Sensors[i].Reading = redact(profile.Sensors[i].Reading)
		profile.Sensors[i].Unit = redact(profile.Sensors[i].Unit)
		profile.Sensors[i].Status = redact(profile.Sensors[i].Status)
	}
	profile.Events = append([]model.Event{}, profile.Events...)
	for i := range profile.Events {
		profile.Events[i].ID = redact(profile.Events[i].ID)
		profile.Events[i].Timestamp = redact(profile.Events[i].Timestamp)
		profile.Events[i].Description = redact(profile.Events[i].Description)
		profile.Events[i].Severity = redact(profile.Events[i].Severity)
	}
	profile.Issues = append([]string{}, profile.Issues...)
	for i := range profile.Issues {
		profile.Issues[i] = redact(profile.Issues[i])
	}
	return profile
}

func redactDetail(detail string, node model.NodeContext) string {
	if node.BMC != nil {
		for _, value := range []string{node.BMC.Password, node.BMC.Username} {
			if value != "" {
				detail = strings.ReplaceAll(detail, value, "[REDACTED]")
			}
		}
	}
	if raw, ok := node.Extra["url"].(string); ok && raw != "" {
		detail = strings.ReplaceAll(detail, raw, "[REDACTED]")
		if parsed, err := url.Parse(raw); err == nil && parsed.User != nil {
			if username := parsed.User.Username(); username != "" {
				detail = strings.ReplaceAll(detail, username, "[REDACTED]")
			}
			if password, ok := parsed.User.Password(); ok && password != "" {
				detail = strings.ReplaceAll(detail, password, "[REDACTED]")
			}
		}
	}
	return detail
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func methodNotAllowed(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	writeError(w, http.StatusMethodNotAllowed, fmt.Sprintf("method not allowed; use %s", allowed))
}
