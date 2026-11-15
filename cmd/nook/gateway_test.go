package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type memoryKeys map[string]string

func (m memoryKeys) Put(n, v string) error        { m[n] = v; return nil }
func (m memoryKeys) Get(n string) (string, error) { return m[n], nil }
func (m memoryKeys) Delete(n string) error        { delete(m, n); return nil }

func TestNetworkAddressPolicy(t *testing.T) {
	for _, tc := range []struct {
		mode, ip string
		want     bool
	}{
		{"lan", "192.168.64.1", false}, {"lan+", "192.168.64.1", false}, {"lan", "1.1.1.1", false}, {"lan", "192.168.1.20", true}, {"lan", "fd00::20", true},
		{"internet", "192.168.1.20", false}, {"internet", "100.64.0.1", false}, {"internet", "1.1.1.1", true},
		{"lan+", "192.168.1.20", true}, {"lan+", "1.1.1.1", true},
		{"lan+", "127.0.0.1", false}, {"lan+", "169.254.169.254", false}, {"lan", "::ffff:1.1.1.1", false},
		{"internet", "::ffff:192.168.1.20", false}, {"unknown", "1.1.1.1", false},
	} {
		if got := addressAllowed(tc.mode, netip.MustParseAddr(tc.ip)); got != tc.want {
			t.Errorf("%s %s: %v", tc.mode, tc.ip, got)
		}
	}
}
func TestServiceSecretsNeverWrittenToConfiguration(t *testing.T) {
	a, _, _ := newTestApp(&fakeRunner{})
	a.StateDir = t.TempDir()
	keys := memoryKeys{}
	a.Keys = keys
	a.Stdin = strings.NewReader("test-secret")
	if err := a.serviceCLI([]string{"add", "openrouter", "https://openrouter.ai/api/v1", "--key-stdin"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(a.StateDir, "services.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("test-secret")) {
		t.Fatal("secret persisted in config")
	}
	if keys["service/openrouter"] != "test-secret" {
		t.Fatal("credential not stored")
	}
	if err := a.serviceCLI([]string{"add", "openrouter", "https://evil.example", "--key-stdin"}); err == nil {
		t.Fatal("silently retargeted credential")
	}
}
func TestGatewayRejectsBypasses(t *testing.T) {
	a, _, _ := newTestApp(&fakeRunner{outputFn: func([]string) ([]byte, error) { return []byte("lan-only"), nil }})
	a.StateDir = t.TempDir()
	a.Keys = memoryKeys{}
	if err := a.saveServices(Services{Services: map[string]Service{"model": {Endpoint: "https://1.1.1.1"}}}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := a.loadServices()
	for _, tc := range []struct {
		method, path, token string
		status              int
	}{
		{"CONNECT", "http://example.com:443", cfg.Token, 404},
		{"GET", "/services/model/admin", cfg.Token, 403},
		{"GET", "/services/model/models?target=evil", cfg.Token, 403},
		{"GET", "/services/model/models", "wrong", 401},
		{"GET", "/services/model/models", cfg.Token, 502},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		a.gatewayHandler().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d want %d: %s", tc.method, tc.path, w.Code, tc.status, w.Body.String())
		}
	}
}
func TestCredentialRequiresTLS(t *testing.T) {
	if validateService("model", Service{Endpoint: "http://192.168.1.20", Credential: "key"}) == nil {
		t.Fatal("credential allowed over HTTP")
	}
	for _, u := range []string{"https://user:pass@example.com", "https://example.com?key=secret", "file:///etc/passwd"} {
		if validateService("model", Service{Endpoint: u}) == nil {
			t.Errorf("accepted %s", u)
		}
	}
}
func TestPolicyDialBlocksHostLoopback(t *testing.T) {
	if _, err := policyDial("lan+")(context.Background(), "tcp", "127.0.0.1:12345"); err == nil {
		t.Fatal("gateway allowed host loopback")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestGatewayForwardsOnlyToConfiguredService(t *testing.T) {
	a, _, _ := newTestApp(&fakeRunner{outputFn: func([]string) ([]byte, error) { return []byte("lan"), nil }})
	a.StateDir = t.TempDir()
	a.Keys = memoryKeys{"test-key": "upstream-secret"}
	if err := a.saveServices(Services{Services: map[string]Service{"model": {Endpoint: "https://provider.example/api/v1", Credential: "test-key"}}}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := a.loadServices()
	for _, status := range []int{200, 302} {
		called := false
		transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			called = true
			if r.URL.String() != "https://provider.example/api/v1/chat/completions" || r.Host != "provider.example" {
				t.Errorf("wrong upstream %s %s", r.URL, r.Host)
			}
			if r.Header.Get("Authorization") != "Bearer upstream-secret" {
				t.Error("missing upstream credential")
			}
			if r.Header.Get("X-Agent-Header") != "" {
				t.Error("forwarded untrusted header")
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://evil.example"}}, Body: io.NopCloser(strings.NewReader("model response"))}, nil
		})
		r := httptest.NewRequest("POST", "/services/model/chat/completions", strings.NewReader(`{"messages":[]}`))
		r.Header.Set("Authorization", "Bearer "+cfg.Token)
		r.Header.Set("X-Agent-Header", "untrusted")
		w := httptest.NewRecorder()
		a.gatewayHandlerWithTransport(transport).ServeHTTP(w, r)
		if !called {
			t.Fatal("did not forward")
		}
		want := 200
		if status == 302 {
			want = 502
		}
		if w.Code != want {
			t.Errorf("got %d want %d", w.Code, want)
		}
		if strings.Contains(w.Body.String(), "upstream-secret") {
			t.Error("response exposed credential")
		}
	}
}

func TestGatewayLifecycle(t *testing.T) {
	if os.Getenv("NOOK_TEST_LISTEN") != "1" {
		t.Skip("set NOOK_TEST_LISTEN=1 to exercise local TCP and Unix listeners")
	}
	a, _, _ := newTestApp(&fakeRunner{})
	dir, err := os.MkdirTemp("/private/tmp", "nook-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	a.StateDir = dir
	done := make(chan error, 1)
	go func() { done <- a.serveGatewayAt("127.0.0.1:0") }()
	client := a.controlClient()
	defer client.CloseIdleConnections()
	ready := false
	for range 100 {
		r, e := client.Get("http://nook/health")
		if e == nil {
			r.Body.Close()
			ready = r.StatusCode == 200
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !ready {
		t.Fatal("gateway did not become ready")
	}
	if err := a.stopGateway(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("gateway did not stop")
	}
	if _, err := os.Stat(filepath.Join(dir, "gateway.sock")); !os.IsNotExist(err) {
		t.Fatal("control socket not removed")
	}
}
