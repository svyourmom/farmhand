package ipmi

import (
	"strings"
	"time"

	"github.com/svyourmom/farmhand/internal/model"
)

func parseFirmware(output string) string {
	values := keyValues(output)
	for _, key := range []string{"firmware revision", "firmware version", "device firmware revision"} {
		if value := values[key]; value != "" {
			return value
		}
	}
	return ""
}

func parseFRU(output string) (string, string) {
	values := keyValues(output)
	manufacturer := firstValue(values, "product manufacturer", "board manufacturer", "chassis manufacturer")
	model := firstValue(values, "product name", "board product name", "chassis part number")
	return manufacturer, model
}

func firstValue(values map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := values[key]; value != "" {
			return value
		}
	}
	return ""
}

func keyValues(output string) map[string]string {
	values := make(map[string]string)
	for _, line := range strings.Split(output, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		value := strings.TrimSpace(parts[1])
		if key != "" && value != "" {
			values[key] = value
		}
	}
	return values
}

func parsePowerState(output string) string {
	lower := strings.ToLower(output)
	switch {
	case strings.Contains(lower, "chassis power is on") || strings.Contains(lower, "power status : on"):
		return "on"
	case strings.Contains(lower, "chassis power is off") || strings.Contains(lower, "power status : off"):
		return "off"
	default:
		return "unknown"
	}
}

// parseSensors accepts both the usual ipmitool six-column format
// (ID, Name, Type, Reading, Units, Event) and smaller vendor-specific formats.
// A header row, when present, determines the column mapping.
func parseSensors(output string) []model.Sensor {
	sensors := []model.Sensor{}
	var columns map[string]int
	for _, line := range strings.Split(output, "\n") {
		fields := pipeFields(line)
		if len(fields) < 3 {
			continue
		}
		if isSensorHeader(fields) {
			columns = sensorColumns(fields)
			continue
		}
		if sensor, ok := sensorFromFields(fields, columns); ok {
			sensors = append(sensors, sensor)
		}
	}
	return sensors
}

func pipeFields(line string) []string {
	fields := strings.Split(line, "|")
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	return fields
}

func isSensorHeader(fields []string) bool {
	if len(fields) < 3 || (!strings.EqualFold(fields[0], "id") && !strings.EqualFold(fields[0], "name") && !strings.EqualFold(fields[0], "sensor")) {
		return false
	}
	for _, field := range fields {
		switch strings.ToLower(field) {
		case "name", "reading", "units", "unit", "event", "status":
			return true
		}
	}
	return false
}

func sensorColumns(fields []string) map[string]int {
	columns := make(map[string]int)
	for i, field := range fields {
		key := strings.ToLower(field)
		switch key {
		case "units":
			key = "unit"
		case "event", "status":
			key = "status"
		}
		columns[key] = i
	}
	return columns
}

func sensorFromFields(fields []string, columns map[string]int) (model.Sensor, bool) {
	if len(columns) > 0 {
		name := columnValue(fields, columns, "name")
		if name == "" {
			return model.Sensor{}, false
		}
		status := columnValue(fields, columns, "status")
		if status == "" {
			status = "unknown"
		}
		return model.Sensor{
			Name: name, Reading: columnValue(fields, columns, "reading"),
			Unit: columnValue(fields, columns, "unit"), Status: normalizeSensorStatus(status),
		}, true
	}

	// Without a header, recognize the common layouts by field count.
	var sensor model.Sensor
	switch {
	case len(fields) >= 6:
		// ID | Name | Type | Reading | Units | Event
		sensor = model.Sensor{Name: fields[1], Reading: fields[3], Unit: fields[4], Status: normalizeSensorStatus(fields[5])}
	case len(fields) == 5:
		// ID | Name | Reading | Units | Event
		sensor = model.Sensor{Name: fields[1], Reading: fields[2], Unit: fields[3], Status: normalizeSensorStatus(fields[4])}
	case len(fields) == 4:
		// Name | Reading | Units | Event
		sensor = model.Sensor{Name: fields[0], Reading: fields[1], Unit: fields[2], Status: normalizeSensorStatus(fields[3])}
	case len(fields) == 3:
		// Name | Reading | Units (the event state is unavailable).
		sensor = model.Sensor{Name: fields[0], Reading: fields[1], Unit: fields[2], Status: string(model.HealthUnknown)}
	default:
		return model.Sensor{}, false
	}
	if sensor.Name == "" {
		return model.Sensor{}, false
	}
	return sensor, true
}

func columnValue(fields []string, columns map[string]int, key string) string {
	index, ok := columns[key]
	if !ok || index >= len(fields) {
		return ""
	}
	return fields[index]
}

func normalizeSensorStatus(value string) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	switch {
	case lower == "cr", strings.Contains(lower, "critical"), strings.Contains(lower, "unrecover"), strings.Contains(lower, "fail"):
		return "critical"
	case lower == "wr", strings.Contains(lower, "warn"):
		return "warning"
	case lower == "ok", lower == "0x0000", lower == "normal":
		return "ok"
	case lower == "nr", lower == "ns", lower == "na", lower == "unc", lower == "disabled", lower == "no reading", lower == "", lower == "unknown":
		return "unknown"
	default:
		return "unknown"
	}
}

// parseEvents accepts both simple ID | timestamp | description rows and the
// standard ipmitool SEL layout with separate date and time columns.
func parseEvents(output string) []model.Event {
	events := []model.Event{}
	for _, line := range strings.Split(output, "\n") {
		fields := pipeFields(line)
		if len(fields) < 2 || fields[0] == "" || strings.EqualFold(fields[0], "id") {
			continue
		}
		event := model.Event{ID: fields[0], Severity: eventSeverity(line)}
		switch {
		case len(fields) >= 4 && isDate(fields[1]) && isClock(fields[2]):
			event.Timestamp = normalizeEventTime(fields[1] + " " + fields[2])
			event.Description = strings.Join(fields[3:], " | ")
		case len(fields) >= 3:
			event.Timestamp = normalizeEventTime(fields[1])
			event.Description = strings.Join(fields[2:], " | ")
		default:
			event.Description = fields[1]
		}
		events = append(events, event)
	}
	return events
}

func isDate(value string) bool {
	for _, layout := range []string{"2006-01-02", "02/01/2006", "01/02/2006", "02/01/06", "01/02/06"} {
		if _, err := time.Parse(layout, value); err == nil {
			return true
		}
	}
	return false
}

func isClock(value string) bool {
	for _, layout := range []string{"15:04:05", "15:04"} {
		if _, err := time.Parse(layout, value); err == nil {
			return true
		}
	}
	return false
}

func eventSeverity(line string) string {
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "critical"), strings.Contains(lower, "unrecover"), strings.Contains(lower, "fatal"):
		return "critical"
	case strings.Contains(lower, "warning"), strings.Contains(lower, "error"), strings.Contains(lower, "failed"), strings.Contains(lower, "failure"):
		return "warning"
	default:
		return "info"
	}
}

func normalizeEventTime(value string) string {
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05 -0700",
		"2006-01-02 15:04:05 Z07:00",
		"02/01/2006 15:04:05",
		"01/02/2006 15:04:05",
		"02/01/06 15:04:05",
		"01/02/06 15:04:05",
		"02/01/2006 15:04:05 -0700",
		"01/02/2006 15:04:05 -0700",
		"02/01/06 15:04:05 -0700",
		"01/02/06 15:04:05 -0700",
	} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	return value
}
