package ipmi

import "testing"

func TestParseSensorsStandardIPMIToolFormat(t *testing.T) {
	output := "ID | Name | Type | Reading | Units | Event\n" +
		"1 | CPU Temperature | Temperature | +45 | degrees C | 0x0000\n" +
		"2 | Fan 1 | Fan | 0 | RPM | 0x0001\n"
	sensors := parseSensors(output)
	if len(sensors) != 2 {
		t.Fatalf("got %d sensors, want 2: %+v", len(sensors), sensors)
	}
	if sensors[0].Name != "CPU Temperature" || sensors[0].Reading != "+45" || sensors[0].Unit != "degrees C" || sensors[0].Status != "ok" {
		t.Fatalf("unexpected first sensor: %+v", sensors[0])
	}
	if sensors[1].Name != "Fan 1" || sensors[1].Status != "unknown" {
		t.Fatalf("unexpected second sensor: %+v", sensors[1])
	}
}

func TestParseEventsStandardIPMIToolFormat(t *testing.T) {
	output := "ID | Date | Time | Name | Type\n" +
		"1 | 12/20/26 | 11:00:00 | CPU | Critical temperature\n"
	events := parseEvents(output)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1: %+v", len(events), events)
	}
	event := events[0]
	if event.ID != "1" || event.Timestamp != "2026-12-20T11:00:00Z" || event.Severity != "critical" {
		t.Fatalf("unexpected event: %+v", event)
	}
}
