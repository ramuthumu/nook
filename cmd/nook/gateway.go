package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const defaultProxyPort = 47621
const vmHostGatewayIP = "192.168.64.1"

func (a *App) lockState() (func(), error) { return lockDirectory(a.stateDir()) }
func lockDirectory(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
func (a *App) controlClient() *http.Client {
	return &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(a.stateDir(), "gateway.sock"))
	}}}
}
func (a *App) stopGateway() error {
	if _, err := os.Lstat(filepath.Join(a.stateDir(), "gateway.sock")); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	client := a.controlClient()
	defer client.CloseIdleConnections()
	resp, err := client.Post("http://nook/stop", "", nil)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil
		}
		return fmt.Errorf("stop gateway: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New("gateway refused shutdown")
	}
	return nil
}
func (a *App) ensureGateway() error {
	unlock, err := a.lockState()
	if err != nil {
		return err
	}
	defer unlock()
	client := a.controlClient()
	defer client.CloseIdleConnections()
	if r, e := client.Get("http://nook/health"); e == nil {
		r.Body.Close()
		if r.StatusCode == 200 {
			return nil
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "gateway", "serve")
	cmd.Env = append(os.Environ(), "NOOK_STATE_DIR="+a.stateDir())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// No request bodies, headers, or secrets are written to a daemon log.
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for range 50 {
		if r, e := client.Get("http://nook/health"); e == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				return nil
			}
		}
		select {
		case <-done:
			return errors.New("gateway failed to start; run `nook gateway serve` to see the error")
		case <-time.After(100 * time.Millisecond):
		}
	}
	cmd.Process.Kill()
	return errors.New("gateway startup timed out")
}
func (a *App) currentNetwork() (string, error) {
	out, err := a.Execute([]string{"sh", "-c", `if [ -f /etc/nook-network ]; then cat /etc/nook-network; else printf "%s\n" "$AGENT_VM_LAN"; fi`}, defaultDir, false, true)
	if err != nil {
		return "", err
	}
	mode := DisplayNetworkMode(out)
	if mode != "lan" && mode != "lan+" && mode != "internet" {
		return "", errors.New("unknown network mode")
	}
	return mode, nil
}
func addressAllowed(mode string, ip netip.Addr) bool {
	ip = ip.Unmap()
	// Host loopback, metadata, multicast, and unspecified addresses are never service targets.
	if ip == netip.MustParseAddr(vmHostGatewayIP) || !ip.IsValid() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return false
	}
	private := ip.IsPrivate()
	if mode == "lan" {
		return private
	}
	if mode == "lan+" {
		return ip.IsGlobalUnicast()
	}
	if mode != "internet" || private {
		return false
	}
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "198.18.0.0/15", "240.0.0.0/4", "2001::/32", "2002::/16", "2001:db8::/32"} {
		if netip.MustParsePrefix(p).Contains(ip) {
			return false
		}
	}
	return ip.IsGlobalUnicast() && (ip.Is4() || netip.MustParsePrefix("2000::/3").Contains(ip))
}
func policyDial(mode string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, errors.New("service DNS lookup failed")
		}
		if len(ips) == 0 {
			return nil, errors.New("service has no addresses")
		}
		for _, ip := range ips {
			if !addressAllowed(mode, ip) {
				return nil, fmt.Errorf("destination blocked by %s network mode", mode)
			}
		}
		// Dial the checked IP directly so a second DNS lookup cannot change the destination.
		var last error
		for _, ip := range ips {
			c, e := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if e == nil {
				return c, nil
			}
			last = e
		}
		return nil, last
	}
}

// Only model operations are exposed; arbitrary paths and CONNECT tunnels are rejected.
func modelOperation(method, path string) bool {
	switch method + " " + path {
	case "GET /models", "POST /chat/completions", "POST /completions", "POST /responses", "POST /embeddings",
		"GET /api/tags", "POST /api/chat", "POST /api/generate", "POST /api/embed", "POST /api/embeddings", "POST /api/show":
		return true
	}
	return false
}
func (a *App) gatewayHandler() http.Handler { return a.gatewayHandlerWithTransport(nil) }

func (a *App) gatewayHandlerWithTransport(testTransport http.RoundTripper) http.Handler {
	// Gateway lifetime is one policy epoch; CLI policy changes stop it first.
	mode, policyErr := a.currentNetwork()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := a.loadServices()
		if err != nil {
			http.Error(w, "service configuration unavailable", 503)
			return
		}
		partsAuth := strings.Fields(r.Header.Get("Authorization"))
		token := ""
		if len(partsAuth) == 2 && strings.EqualFold(partsAuth[0], "Bearer") && len(r.Header.Values("Authorization")) == 1 {
			token = partsAuth[1]
		}
		if c.Token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(c.Token)) != 1 {
			http.Error(w, "gateway authentication required", 401)
			return
		}
		parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/services/"), "/", 2)
		if !strings.HasPrefix(r.URL.Path, "/services/") || len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		s, ok := c.Services[parts[0]]
		path := "/" + parts[1]
		if !ok || !modelOperation(r.Method, path) || r.URL.RawQuery != "" || r.Header.Get("Upgrade") != "" {
			http.Error(w, "service operation not allowed", 403)
			return
		}
		if err := validateService(parts[0], s); err != nil {
			http.Error(w, "invalid service configuration", 503)
			return
		}
		if policyErr != nil {
			http.Error(w, "network policy unavailable; request blocked", 503)
			return
		}
		u, _ := url.Parse(s.Endpoint)
		key := ""
		if s.Credential != "" {
			key, err = a.credentialStore().Get(s.Credential)
			if err != nil {
				http.Error(w, "service credential unavailable in Mac Keychain", 503)
				return
			}
		}
		tr := &http.Transport{DialContext: policyDial(mode), DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 15 * time.Minute}
		defer tr.CloseIdleConnections()
		var transport http.RoundTripper = tr
		if testTransport != nil {
			transport = testTransport
		}
		proxy := &httputil.ReverseProxy{Transport: transport, FlushInterval: -1,
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.Out.URL = &url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimRight(u.Path, "/") + path}
				pr.Out.Host = u.Host
				// Forward only protocol headers; agents cannot smuggle credentials into arbitrary headers.
				pr.Out.Header = make(http.Header)
				pr.Out.Header.Set("Content-Type", "application/json")
				pr.Out.Header.Set("Accept", pr.In.Header.Get("Accept"))
				if key != "" {
					pr.Out.Header.Set("Authorization", "Bearer "+key)
				}
			},
			ModifyResponse: func(resp *http.Response) error {
				if resp.StatusCode >= 300 && resp.StatusCode < 400 {
					return errors.New("service redirect blocked")
				}
				return nil
			},
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) {
				http.Error(w, "Service request failed or was blocked by network mode "+mode, 502)
			},
		}
		proxy.ServeHTTP(w, r)
	})
}
func (a *App) serveGateway() error {
	return a.serveGatewayAt(fmt.Sprintf("%s:%d", vmHostGatewayIP, defaultProxyPort))
}

func (a *App) serveGatewayAt(address string) error {
	// The fixed listener is also the daemon singleton lock. Never fall back to another port.
	ln, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer ln.Close()
	path := filepath.Join(a.stateDir(), "gateway.sock")
	if err := os.MkdirAll(a.stateDir(), 0700); err != nil {
		return err
	}
	os.Remove(path)
	ctl, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer ctl.Close()
	defer os.Remove(path)
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	srv := &http.Server{Handler: a.gatewayHandler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	done := make(chan struct{})
	var stopOnce sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	mux.HandleFunc("/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		srv.Close()
		io.WriteString(w, "stopped")
		http.NewResponseController(w).Flush()
		stopOnce.Do(func() { close(done) })
	})
	control := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	defer control.Close()
	go control.Serve(ctl)
	go srv.Serve(ln)
	<-done
	return nil
}
func (a *App) serviceEnvironment() ([]string, error) {
	c, err := a.loadServices()
	if err != nil {
		return nil, err
	}
	if len(c.Services) == 0 {
		return nil, nil
	}
	if err := a.ensureGateway(); err != nil {
		return nil, err
	}
	env := []string{"NOOK_GATEWAY_TOKEN=" + c.Token}
	for n := range c.Services {
		env = append(env, fmt.Sprintf("NOOK_%s_BASE_URL=http://%s:%d/services/%s", envName(n), vmHostGatewayIP, defaultProxyPort, n))
	}
	return env, nil
}
