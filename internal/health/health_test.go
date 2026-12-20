package health

import (
	"testing"

	"github.com/svyourmom/farmhand/internal/model"
)

func TestCalculate(t *testing.T) {
	tests := []struct {
		name    string
		profile model.Profile
		want    model.Health
	}{
		{name: "unreachable", profile: model.Profile{Reachable: false}, want: model.HealthUnknown},
		{name: "ok", profile: model.Profile{Reachable: true, Sensors: []model.Sensor{{Status: "ok"}}}, want: model.HealthOK},
		{name: "warning", profile: model.Profile{Reachable: true, Sensors: []model.Sensor{{Status: "warning"}}}, want: model.HealthDegraded},
		{name: "unknown sensor", profile: model.Profile{Reachable: true, Sensors: []model.Sensor{{Status: "unknown"}}}, want: model.HealthDegraded},
		{name: "critical sensor", profile: model.Profile{Reachable: true, Sensors: []model.Sensor{{Status: "critical"}}}, want: model.HealthCritical},
		{name: "critical event", profile: model.Profile{Reachable: true, Events: []model.Event{{Severity: "critical"}}}, want: model.HealthCritical},
		{name: "partial collection", profile: model.Profile{Reachable: true, Issues: []string{"sel list unavailable"}}, want: model.HealthDegraded},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Calculate(test.profile); got != test.want {
				t.Fatalf("got %s, want %s", got, test.want)
			}
		})
	}
}
