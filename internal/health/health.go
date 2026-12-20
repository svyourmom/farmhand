// Package health calculates normalized node health from IPMI data.
package health

import (
	"strings"

	"github.com/svyourmom/farmhand/internal/model"
)

// Calculate applies Farmhand's health precedence: critical, degraded, ok.
func Calculate(profile model.Profile) model.Health {
	if !profile.Reachable {
		return model.HealthUnknown
	}
	state := model.HealthOK
	for _, sensor := range profile.Sensors {
		switch normalize(sensor.Status) {
		case "critical":
			return model.HealthCritical
		case "warning", "unknown":
			state = model.HealthDegraded
		}
	}
	for _, event := range profile.Events {
		switch normalize(event.Severity) {
		case "critical":
			return model.HealthCritical
		case "warning":
			state = model.HealthDegraded
		}
	}
	if len(profile.Issues) > 0 {
		state = model.HealthDegraded
	}
	return state
}

func normalize(value string) string {
	value = strings.ToLower(value)
	switch {
	case strings.Contains(value, "critical"), strings.Contains(value, "unrecover"), strings.Contains(value, "failure"), strings.Contains(value, "failed"):
		return "critical"
	case strings.Contains(value, "warn"):
		return "warning"
	case value == "unknown", value == "nr", value == "ns", value == "na", value == "disabled", value == "no reading":
		return "unknown"
	default:
		return value
	}
}
