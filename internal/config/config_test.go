package config

import "testing"

func TestValidateHTTPURL(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:8081",
		"https://farmhand.example.com/base",
		"HTTPS://farmhand.example.com",
	}
	for _, raw := range valid {
		if err := validateHTTPURL(raw, true); err != nil {
			t.Errorf("valid URL %q rejected: %v", raw, err)
		}
	}
	invalid := []string{
		"", "example.com", "ftp://example.com", "http://", "http://:8081",
		"http://example.com/", "http://user:pass@example.com",
		"http://example.com?query=value", "http://example.com#fragment",
	}
	for _, raw := range invalid {
		if err := validateHTTPURL(raw, true); err == nil {
			t.Errorf("invalid URL %q accepted", raw)
		}
	}
	if err := validateHTTPURL("http://example.com/", false); err != nil {
		t.Errorf("FastFarm base URL with trailing slash rejected: %v", err)
	}
}
