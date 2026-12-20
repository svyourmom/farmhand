package fastfarm

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestRegisterSendsManifest(t *testing.T) {
	var received Manifest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/plugins/register" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	registrar := &Registrar{BaseURL: server.URL, CallbackURL: "http://127.0.0.1:8081", Version: "1.0.0", Client: server.Client()}
	if err := registrar.Register(context.Background()); err != nil {
		t.Fatal(err)
	}
	if received.Name != PluginName || received.CallbackURL != "http://127.0.0.1:8081" || !received.NeedsBMCCreds {
		t.Fatalf("unexpected registration: %+v", received)
	}
}

func TestRunRetriesRegistration(t *testing.T) {
	var mu sync.Mutex
	attempts := 0
	registered := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		attempts++
		current := attempts
		mu.Unlock()
		if current == 1 {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		once.Do(func() { close(registered) })
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	registrar := &Registrar{
		BaseURL: server.URL, CallbackURL: "http://127.0.0.1:8081", Version: "1.0.0",
		Client: server.Client(), Logger: log.New(io.Discard, "", 0), Interval: 10 * time.Millisecond,
	}
	done := make(chan struct{})
	go func() {
		registrar.Run(ctx)
		close(done)
	}()
	select {
	case <-registered:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("registration was not retried")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("registration loop did not stop")
	}
	mu.Lock()
	got := attempts
	mu.Unlock()
	if got < 2 {
		t.Fatalf("got %d registration attempts, want at least 2", got)
	}
}

func TestRegisterRejectsFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	registrar := &Registrar{BaseURL: server.URL, CallbackURL: "http://127.0.0.1:8081", Version: "1.0.0", Client: server.Client()}
	if err := registrar.Register(context.Background()); err == nil {
		t.Fatal("expected registration error")
	}
}
