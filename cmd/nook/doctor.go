package main

import (
	"fmt"
	"os"

	"path/filepath"
)

// doctor is read-only: it does not start the VM, fetch credentials, or change policy.
func (a *App) doctor() error {
	if _, err := os.Stat(containerExecutable()); err != nil {
		return fmt.Errorf("Apple container runtime: %w", err)
	}
	fmt.Fprintln(a.Stdout, "PASS: Apple container executable found")
	data, err := a.Inspect()
	if err != nil {
		return err
	}
	fmt.Fprintln(a.Stdout, "PASS: managed VM configuration has no host mounts, SSH forwarding, or published sockets")
	status, _ := data["status"].(map[string]any)
	if status["state"] == "running" {
		mode, err := a.currentNetwork()
		if err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "Network mode: %s\n", mode)
	} else {
		fmt.Fprintln(a.Stdout, "VM stopped: live network policy check skipped")
	}
	c, err := a.loadServices()
	if err != nil {
		return err
	}
	for n, s := range c.Services {
		if err := validateService(n, s); err != nil {
			return fmt.Errorf("service %s: %w", n, err)
		}
	}
	fmt.Fprintf(a.Stdout, "PASS: %d service configurations valid; credentials were not read\n", len(c.Services))
	if _, err := os.Stat(filepath.Join(a.vaultDir(), "secrets.json")); err == nil {
		fmt.Fprintln(a.Stdout, "ACTION: legacy plaintext secrets.json exists; re-add needed model services using Keychain and remove obsolete secrets")
	}
	fmt.Fprintln(a.Stdout, "OAuth login may expose access tokens inside the VM. Service API keys stay on the Mac.")
	fmt.Fprintln(a.Stdout, "NOT CHECKED: live egress enforcement, provider compatibility, Keychain access, or proxy bypass. Configuration checks are not an isolation test.")
	return nil
}
