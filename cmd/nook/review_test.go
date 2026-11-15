package main

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func futureAuth(refresh string) []byte {
	jwt := "x." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, time.Now().Add(72*time.Hour).Unix()))) + ".x"
	return []byte(fmt.Sprintf(`{"tokens":{"access_token":%q,"refresh_token":%q}}`, jwt, refresh))
}
func TestOAuthMigrationPreservesExistingVault(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("NOOK_VAULT_DIR", "")
	a, _, _ := newTestApp(&fakeRunner{})
	a.StateDir = t.TempDir()
	a.RootDir = t.TempDir()
	old := filepath.Join(a.RootDir, ".state", "vault", "codex-auth.json")
	if err := atomicWrite(old, futureAuth("legacy")); err != nil {
		t.Fatal(err)
	}
	if err := a.SyncAgentCredentials(); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(a.vaultDir(), "codex-auth.json")
	raw, _ := os.ReadFile(dest)
	if !strings.Contains(string(raw), "legacy") {
		t.Fatal("legacy token was not migrated")
	}
	if err := atomicWrite(dest, futureAuth("newer")); err != nil {
		t.Fatal(err)
	}
	if err := a.SyncAgentCredentials(); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(dest)
	if !strings.Contains(string(raw), "newer") {
		t.Fatal("migration overwrote newer token")
	}
}
func TestConcurrentRefreshUsesTokenOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("NOOK_VAULT_DIR", "")
	state := t.TempDir()
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		time.Sleep(30 * time.Millisecond)
		auth := string(futureAuth("rotated"))
		start := strings.Index(auth, `"access_token":`) + len(`"access_token":`)
		end := strings.Index(auth[start:], `,`) + start
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":` + auth[start:end] + `,"refresh_token":"rotated"}`)), Header: http.Header{}}, nil
	})}
	if err := atomicWrite(filepath.Join(state, "vault", "codex-auth.json"), []byte(`{"tokens":{"access_token":"expired","refresh_token":"single-use"}}`)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a, _, _ := newTestApp(&fakeRunner{})
			a.StateDir = state
			a.RootDir = t.TempDir()
			a.OAuthClient = client
			errs <- a.SyncAgentCredentials()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("refresh called %d times", calls.Load())
	}
}
func TestCanceledLoginKeepsVault(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("NOOK_VAULT_DIR", "")
	a, _, _ := newTestApp(&fakeRunner{outputFn: func([]string) ([]byte, error) { return []byte(`{"tokens":{"access_token":"partial"}}`), nil }})
	a.StateDir = t.TempDir()
	a.RootDir = t.TempDir()
	path := filepath.Join(a.vaultDir(), "codex-auth.json")
	if err := atomicWrite(path, futureAuth("working")); err != nil {
		t.Fatal(err)
	}
	unlock, err := lockDirectory(a.vaultDir())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := a.EvacuateInteractiveLogin("codex"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "working") {
		t.Fatal("partial login overwrote vault")
	}
}
func TestBearerAndPolicySnapshot(t *testing.T) {
	var calls int
	a, _, _ := newTestApp(&fakeRunner{outputFn: func([]string) ([]byte, error) { calls++; return []byte("lan-only"), nil }})
	a.StateDir = t.TempDir()
	if err := a.saveServices(Services{Services: map[string]Service{}}); err != nil {
		t.Fatal(err)
	}
	c, _ := a.loadServices()
	h := a.gatewayHandler()
	for _, tc := range []struct {
		auth string
		want int
	}{{c.Token, 401}, {"bearer " + c.Token, 404}, {"Bearer " + c.Token, 404}, {"Basic " + c.Token, 401}} {
		r := httptest.NewRequest("GET", "/invalid", nil)
		r.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("authentication status %d want %d", w.Code, tc.want)
		}
	}
	if calls != 1 {
		t.Fatalf("spawned %d policy reads", calls)
	}
}
func TestDoctorStoppedVM(t *testing.T) {
	a, out, _ := newTestApp(&fakeRunner{outputFn: func(args []string) ([]byte, error) {
		if args[0] != "inspect" {
			t.Fatal("doctor executed inside stopped VM")
		}
		return validInspectJSON(nil, "stopped"), nil
	}})
	a.StateDir = t.TempDir()
	if err := a.doctor(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "VM stopped") {
		t.Fatal("missing stopped status")
	}
}
