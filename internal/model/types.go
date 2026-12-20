// Package model contains the wire types shared by the CLI, API, and IPMI executor.
package model

import "time"

// Health is the normalized node health state.
type Health string

const (
	HealthUnknown  Health = "unknown"
	HealthOK       Health = "ok"
	HealthDegraded Health = "degraded"
	HealthCritical Health = "critical"
)

// BMC contains credentials supplied by FastFarm for one request. It is never
// included in a Profile or persisted by Farmhand.
type BMC struct {
	IP       string `json:"ip"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// NodeContext is the FastFarm section 5.2 payload. Extra is intentionally
// open-ended so FastFarm and vendor-specific action options can pass through.
type NodeContext struct {
	NodeID          string         `json:"node_id,omitempty"`
	MAC             string         `json:"mac,omitempty"`
	Hostname        string         `json:"hostname,omitempty"`
	IP              string         `json:"ip,omitempty"`
	Arch            string         `json:"arch,omitempty"`
	Status          string         `json:"status,omitempty"`
	LastBootedImage string         `json:"last_booted_image,omitempty"`
	PinnedImage     string         `json:"pinned_image,omitempty"`
	Tags            []string       `json:"tags,omitempty"`
	ClusterID       string         `json:"cluster_id,omitempty"`
	ClusterRole     string         `json:"cluster_role,omitempty"`
	BMC             *BMC           `json:"bmc,omitempty"`
	Extra           map[string]any `json:"extra,omitempty"`
}

// BMCInfo is non-sensitive inventory returned by a profile.
type BMCInfo struct {
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	Firmware     string `json:"firmware,omitempty"`
}

// Sensor is one normalized IPMI sensor reading.
type Sensor struct {
	Name    string `json:"name"`
	Reading string `json:"reading,omitempty"`
	Unit    string `json:"unit,omitempty"`
	Status  string `json:"status"`
}

// Event is one normalized system event log entry.
type Event struct {
	ID          string `json:"id,omitempty"`
	Timestamp   string `json:"timestamp,omitempty"`
	Description string `json:"description"`
	Severity    string `json:"severity"`
}

// Profile is the only node data retained by the dashboard cache. It contains
// no BMC username or password.
type Profile struct {
	NodeID      string    `json:"node_id"`
	Hostname    string    `json:"hostname,omitempty"`
	BMCIP       string    `json:"bmc_ip"`
	CollectedAt time.Time `json:"collected_at"`
	Reachable   bool      `json:"reachable"`
	Health      Health    `json:"health"`
	PowerState  string    `json:"power_state,omitempty"`
	BMC         BMCInfo   `json:"bmc"`
	Sensors     []Sensor  `json:"sensors"`
	Events      []Event   `json:"events"`
	Issues      []string  `json:"issues,omitempty"`
	Detail      string    `json:"detail"`
}

// ActionResult is returned by capability endpoints. Profile is populated for
// node.profile and is otherwise omitted.
type ActionResult struct {
	Status  string   `json:"status"`
	Detail  string   `json:"detail"`
	Profile *Profile `json:"profile,omitempty"`
}
