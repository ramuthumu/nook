package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"nook/internal/keychain"
)

type CredentialStore interface {
	Put(string, string) error
	Get(string) (string, error)
	Delete(string) error
}
type Service struct {
	Endpoint   string `json:"endpoint"`
	Credential string `json:"credential,omitempty"`
}
type Services struct {
	Token    string             `json:"token"`
	Services map[string]Service `json:"services"`
}

func (a *App) stateDir() string {
	if a.StateDir != "" {
		return a.StateDir
	}
	if d := os.Getenv("NOOK_STATE_DIR"); d != "" {
		return d
	}
	d, err := os.UserConfigDir()
	if err != nil {
		panic(err)
	}
	return filepath.Join(d, "Nook")
}
func (a *App) credentialStore() CredentialStore {
	if a.Keys != nil {
		return a.Keys
	}
	return keychain.Store{}
}
func atomicWrite(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".nook-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func (a *App) loadServices() (Services, error) {
	c := Services{Services: map[string]Service{}}
	raw, err := os.ReadFile(filepath.Join(a.stateDir(), "services.json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(raw, &c)
	if err == nil && (len(c.Token) != 64 || c.Services == nil) {
		err = errors.New("invalid service configuration")
	}
	return c, err
}
func (a *App) saveServices(c Services) error {
	if c.Token == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return err
		}
		c.Token = hex.EncodeToString(b)
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(a.stateDir(), "services.json"), raw)
}

var serviceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,40}$`)

func validateService(name string, s Service) error {
	if !serviceName.MatchString(name) {
		return errors.New("service names must use lowercase letters, digits, and hyphens")
	}
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("endpoint must be an HTTP(S) URL without credentials, query, or fragment")
	}
	if s.Credential != "" && u.Scheme != "https" {
		return errors.New("credential-bearing services require HTTPS")
	}
	return nil
}
func (a *App) serviceCLI(args []string) error {
	if len(args) == 0 {
		return errors.New("Usage: nook service {add NAME URL [--key-stdin]|list|remove NAME}")
	}
	unlock, err := a.lockState()
	if err != nil {
		return err
	}
	defer unlock()
	c, err := a.loadServices()
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		names := make([]string, 0, len(c.Services))
		for n := range c.Services {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			s := c.Services[n]
			auth := "none"
			if s.Credential != "" {
				auth = "Mac Keychain"
			}
			fmt.Fprintf(a.Stdout, "%s  %s  credential: %s\n", n, s.Endpoint, auth)
		}
		return nil
	case "add":
		if len(args) != 3 && !(len(args) == 4 && args[3] == "--key-stdin") {
			return errors.New("Usage: nook service add NAME URL [--key-stdin]")
		}
		n := args[1]
		s := Service{Endpoint: strings.TrimRight(args[2], "/")}
		if len(args) == 4 {
			s.Credential = "service/" + n
		}
		if err := validateService(n, s); err != nil {
			return err
		}
		if _, exists := c.Services[n]; exists {
			return errors.New("service exists; remove it before changing its destination or credential")
		}
		if err := a.stopGateway(); err != nil {
			return err
		}
		if s.Credential != "" {
			raw, err := io.ReadAll(io.LimitReader(a.Stdin, 65537))
			if err != nil {
				return err
			}
			value := strings.TrimSpace(string(raw))
			if value == "" || len(raw) > 65536 {
				return errors.New("provide a nonempty API key on stdin (maximum 64 KiB)")
			}
			if err := a.credentialStore().Put(s.Credential, value); err != nil {
				return err
			}
		}
		c.Services[n] = s
		if err := a.saveServices(c); err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "Added %s. Use $NOOK_%s_BASE_URL and $NOOK_GATEWAY_TOKEN inside Nook.\n", n, envName(n))
		return nil
	case "remove":
		if len(args) != 2 {
			return errors.New("Usage: nook service remove NAME")
		}
		s, ok := c.Services[args[1]]
		if !ok {
			return errors.New("unknown service")
		}
		if err := a.stopGateway(); err != nil {
			return err
		}
		delete(c.Services, args[1])
		if err := a.saveServices(c); err != nil {
			return err
		}
		if s.Credential != "" {
			return a.credentialStore().Delete(s.Credential)
		}
		return nil
	}
	return errors.New("unknown service command")
}
func envName(n string) string { return strings.ToUpper(strings.ReplaceAll(n, "-", "_")) }
