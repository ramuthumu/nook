package main

import (
	"bytes"

	"encoding/base64"

	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"path/filepath"

	"strings"
	"time"
)

const (
	codexAuthGID      = "1001"
	agyAuthGID        = "1002"
	agyOAuthClientID  = "1071006060591-tmhssin2h21lcre235vtolojh4g403ep.apps.googleusercontent.com"
	agyOAuthSecret    = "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"
	codexOAuthClient  = "app_EMoamEEZ73f0CkXaXp7hrann"
	googleTokenURL    = "https://oauth2.googleapis.com/token"
	openaiTokenURL    = "https://auth.openai.com/oauth/token"
	vmCodexAuthPath   = "/home/node/.codex/auth.json"
	vmAgyAuthPath     = "/home/node/.gemini/antigravity-cli/antigravity-oauth-token"
	vmSecretCodexPath = "/run/nook-secrets/codex/auth.json"
	vmSecretAgyPath   = "/run/nook-secrets/agy/antigravity-oauth-token"
)

func (a *App) vaultDir() string {
	if a.VaultDir != "" {
		return a.VaultDir
	}
	if env := os.Getenv("NOOK_VAULT_DIR"); env != "" {
		return env
	}
	return filepath.Join(a.stateDir(), "vault")
}

func (a *App) ensureVaultDir() (string, error) {
	dir := a.vaultDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

// StripCodexRefreshToken returns a sanitized copy of codex auth.json with refresh_token cleared.
func StripCodexRefreshToken(raw []byte) ([]byte, bool, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, false, err
	}
	tokens, ok := doc["tokens"].(map[string]any)
	if !ok {
		return raw, false, nil
	}
	hadRefresh := false
	if rt, _ := tokens["refresh_token"].(string); rt != "" {
		hadRefresh = true
	}
	tokens["refresh_token"] = ""
	out, err := json.Marshal(doc)
	return out, hadRefresh, err
}

// StripAgyRefreshToken returns a sanitized copy of antigravity-oauth-token with refresh_token cleared.
func StripAgyRefreshToken(raw []byte) ([]byte, bool, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, false, err
	}
	tok, ok := doc["token"].(map[string]any)
	if !ok {
		return raw, false, nil
	}
	hadRefresh := false
	if rt, _ := tok["refresh_token"].(string); rt != "" {
		hadRefresh = true
	}
	tok["refresh_token"] = ""
	out, err := json.Marshal(doc)
	return out, hadRefresh, err
}

func refreshAgyTokenIfNeeded(raw []byte, httpClient *http.Client) ([]byte, bool) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return raw, false
	}
	tok, ok := doc["token"].(map[string]any)
	if !ok {
		return raw, false
	}
	rt, _ := tok["refresh_token"].(string)
	if rt == "" {
		return raw, false
	}
	expiryStr, _ := tok["expiry"].(string)
	if expiryStr != "" {
		if exp, err := time.Parse(time.RFC3339Nano, expiryStr); err == nil {
			if time.Until(exp) > 20*time.Minute {
				return raw, false
			}
		}
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	form := url.Values{
		"client_id":     {agyOAuthClientID},
		"client_secret": {agyOAuthSecret},
		"refresh_token": {rt},
		"grant_type":    {"refresh_token"},
	}
	resp, err := httpClient.PostForm(googleTokenURL, form)
	if err != nil {
		return raw, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return raw, false
	}
	var res map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return raw, false
	}
	newAT, _ := res["access_token"].(string)
	if newAT == "" {
		return raw, false
	}
	expIn := 3599.0
	if v, ok := res["expires_in"].(float64); ok && v > 0 {
		expIn = v
	}
	tok["access_token"] = newAT
	tok["expires_in"] = int(expIn)
	tok["expiry"] = time.Now().UTC().Add(time.Duration(expIn) * time.Second).Format(time.RFC3339Nano)
	updated, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return raw, false
	}
	return updated, true
}

func parseJWTExp(jwtStr string) (time.Time, bool) {
	parts := strings.Split(jwtStr, ".")
	if len(parts) < 2 {
		return time.Time{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, false
	}
	var claims map[string]any
	if err := json.Unmarshal(b, &claims); err != nil {
		return time.Time{}, false
	}
	expFloat, ok := claims["exp"].(float64)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(int64(expFloat), 0), true
}

func refreshCodexTokenIfNeeded(raw []byte, httpClient *http.Client) ([]byte, bool) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return raw, false
	}
	tokens, ok := doc["tokens"].(map[string]any)
	if !ok {
		return raw, false
	}
	rt, _ := tokens["refresh_token"].(string)
	if rt == "" {
		return raw, false
	}
	at, _ := tokens["access_token"].(string)
	if exp, ok := parseJWTExp(at); ok {
		if time.Until(exp) > 24*time.Hour {
			return raw, false
		}
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	payload, _ := json.Marshal(map[string]string{
		"grant_type":    "refresh_token",
		"client_id":     codexOAuthClient,
		"refresh_token": rt,
	})
	req, err := http.NewRequest("POST", openaiTokenURL, bytes.NewReader(payload))
	if err != nil {
		return raw, false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return raw, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return raw, false
	}
	var res map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return raw, false
	}
	newAT, _ := res["access_token"].(string)
	if newAT == "" {
		return raw, false
	}
	tokens["access_token"] = newAT
	if newRT, _ := res["refresh_token"].(string); newRT != "" {
		tokens["refresh_token"] = newRT
	}
	if newID, _ := res["id_token"].(string); newID != "" {
		tokens["id_token"] = newID
	}
	doc["last_refresh"] = time.Now().UTC().Format(time.RFC3339Nano)
	updated, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return raw, false
	}
	return updated, true
}

func hasNonEmptyRefreshToken(raw []byte, isCodex bool) bool {
	if isCodex {
		_, had, err := StripCodexRefreshToken(raw)
		return err == nil && had
	}
	_, had, err := StripAgyRefreshToken(raw)
	return err == nil && had
}

// SyncAgentCredentials rescues any un-migrated VM tokens into the Mac vault,
// refreshes expiring tokens on the Mac, strips refresh_tokens (unless keep-refresh is enabled),
// and provisions RAM files in /run/nook-secrets inside the VM.
func (a *App) SyncAgentCredentials() error {
	unlock, err := lockDirectory(a.vaultDir())
	if err != nil {
		return err
	}
	defer unlock()
	return a.syncAgentCredentialsLocked()
}
func (a *App) migrateLegacyCredentials() error {
	if a.VaultDir != "" || os.Getenv("NOOK_VAULT_DIR") != "" {
		return nil
	}
	for _, name := range []string{"codex-auth.json", "agy-oauth.json"} {
		dest := filepath.Join(a.vaultDir(), name)
		if _, err := os.Stat(dest); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(a.RootDir, ".state", "vault", name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !hasNonEmptyRefreshToken(raw, name == "codex-auth.json") {
			return fmt.Errorf("invalid legacy OAuth file: %s", name)
		}
		if err := atomicWrite(dest, raw); err != nil {
			return err
		}
	}
	return nil
}

// readGuestFile reads a small regular file from the VM as the unprivileged user.
// Symlinks, FIFOs, and oversized files are refused so the guest cannot redirect
// or stall the read.
func (a *App) readGuestFile(path string) (string, error) {
	return a.Execute([]string{"sh", "-c", `test -f "$1" && test ! -L "$1" && head -c 65536 -- "$1"`, "nook", path}, defaultDir, false, true)
}

func (a *App) keepRefreshPath() string {
	return filepath.Join(a.stateDir(), "keep-refresh")
}

func (a *App) keepRefreshEnabled() bool {
	if v := strings.TrimSpace(os.Getenv("NOOK_KEEP_REFRESH")); v != "" {
		if v == "0" || strings.EqualFold(v, "false") || strings.EqualFold(v, "off") {
			return false
		}
		if v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "on") {
			return true
		}
	}
	raw, err := os.ReadFile(a.keepRefreshPath())
	if err == nil && strings.TrimSpace(string(raw)) == "off" {
		return false
	}
	return true
}

func (a *App) setKeepRefresh(on bool) error {
	if err := os.MkdirAll(a.stateDir(), 0700); err != nil {
		return err
	}
	val := "off\n"
	if on {
		val = "on\n"
	}
	return atomicWrite(a.keepRefreshPath(), []byte(val))
}

func stageCredentialScript(secretDir, secretPath, linkPath, gid string, payload []byte, keepRefresh bool) string {
	b64 := base64.StdEncoding.EncodeToString(payload)
	dirOwner, dirMode, fileMode := "0:"+gid, "750", "640"
	if keepRefresh {
		dirOwner, dirMode, fileMode = "1000:1000", "700", "600"
	}
	return strings.Join([]string{
		fmt.Sprintf("printf '%%s' '%s' | base64 -d > %s", b64, secretPath),
		fmt.Sprintf("chown -R %s %s", dirOwner, secretDir),
		fmt.Sprintf("chmod %s %s", dirMode, secretDir),
		fmt.Sprintf("chmod %s %s", fileMode, secretPath),
		fmt.Sprintf("ln -sf %s %s", secretPath, linkPath),
		fmt.Sprintf("chown -h 1000:1000 %s", linkPath),
	}, "\n")
}

func (a *App) syncAgentCredentialsLocked() error {
	if err := a.migrateLegacyCredentials(); err != nil {
		return err
	}

	dir, err := a.ensureVaultDir()
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	codexVault := filepath.Join(dir, "codex-auth.json")
	agyVault := filepath.Join(dir, "agy-oauth.json")

	// 1. Check host files if readable and newer, else rescue from VM if vault is missing
	if home != "" {
		hostCodex := filepath.Join(home, ".codex", "auth.json")
		if raw, err := os.ReadFile(hostCodex); err == nil && hasNonEmptyRefreshToken(raw, true) {
			if _, err := os.Stat(codexVault); os.IsNotExist(err) {
				if err := atomicWrite(codexVault, raw); err != nil {
					return err
				}
			}
		}
		hostAgy := filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token")
		if raw, err := os.ReadFile(hostAgy); err == nil && hasNonEmptyRefreshToken(raw, false) {
			if _, err := os.Stat(agyVault); os.IsNotExist(err) {
				if err := atomicWrite(agyVault, raw); err != nil {
					return err
				}
			}
		}
	}

	if _, err := os.Stat(codexVault); os.IsNotExist(err) {
		if out, err := a.readGuestFile(vmCodexAuthPath); err == nil {
			raw := []byte(strings.TrimSpace(out))
			if hasNonEmptyRefreshToken(raw, true) {
				if err := atomicWrite(codexVault, raw); err != nil {
					return err
				}
			}
		}
	}
	if _, err := os.Stat(agyVault); os.IsNotExist(err) {
		if out, err := a.readGuestFile(vmAgyAuthPath); err == nil {
			raw := []byte(strings.TrimSpace(out))
			if hasNonEmptyRefreshToken(raw, false) {
				if err := atomicWrite(agyVault, raw); err != nil {
					return err
				}
			}
		}
	}

	// 2. Refresh if needed & build payloads for VM RAM tmpfs
	keepRefresh := a.keepRefreshEnabled()
	var scriptParts []string
	scriptParts = append(scriptParts, "set -eu", "mkdir -p /run/nook-secrets/codex /run/nook-secrets/agy /home/node/.codex /home/node/.gemini/antigravity-cli")

	if raw, err := os.ReadFile(codexVault); err == nil {
		if refreshed, ok := refreshCodexTokenIfNeeded(raw, a.OAuthClient); ok {
			raw = refreshed
			if err := atomicWrite(codexVault, raw); err != nil {
				return err
			}
		}
		// Codex refresh tokens rotate on use. An in-VM refresh would invalidate the
		// vault copy, so codex always receives a stripped token, even with keep-refresh.
		if stripped, _, stripErr := StripCodexRefreshToken(raw); stripErr == nil {
			scriptParts = append(scriptParts, stageCredentialScript("/run/nook-secrets/codex", vmSecretCodexPath, vmCodexAuthPath, codexAuthGID, stripped, false))
		}
	}

	if raw, err := os.ReadFile(agyVault); err == nil {
		if refreshed, ok := refreshAgyTokenIfNeeded(raw, a.OAuthClient); ok {
			raw = refreshed
			if err := atomicWrite(agyVault, raw); err != nil {
				return err
			}
		}
		payload := raw
		if !keepRefresh {
			stripped, _, stripErr := StripAgyRefreshToken(raw)
			if stripErr == nil {
				payload = stripped
			} else {
				payload = nil
			}
		}
		if payload != nil {
			scriptParts = append(scriptParts, stageCredentialScript("/run/nook-secrets/agy", vmSecretAgyPath, vmAgyAuthPath, agyAuthGID, payload, keepRefresh))
		}
	}

	if len(scriptParts) <= 2 {
		return nil
	}
	_, err = a.Execute([]string{"sh", "-c", strings.Join(scriptParts, "\n")}, defaultDir, true, true)
	return err
}

// PrepareInteractiveLogin makes the target credential file writable inside the VM during
// `nook login codex|agy`, and EvacuateInteractiveLogin moves the resulting token into
// the Mac vault and restores the stripped RAM symlink afterward.
func (a *App) PrepareInteractiveLogin(target string) error {
	path := vmCodexAuthPath
	if target == "agy" {
		path = vmAgyAuthPath
	}
	_, err := a.Execute([]string{"sh", "-c", fmt.Sprintf("rm -f %s && touch %s && chown 1000:1000 %s && chmod 600 %s", path, path, path, path)}, defaultDir, true, true)
	return err
}

// Caller holds the vault lock for the entire interactive login.
func (a *App) EvacuateInteractiveLogin(target string) error {
	dir, err := a.ensureVaultDir()
	if err != nil {
		return err
	}
	path, name := vmCodexAuthPath, "codex-auth.json"
	if target == "agy" {
		path, name = vmAgyAuthPath, "agy-oauth.json"
	}
	out, readErr := a.readGuestFile(path)
	raw := []byte(strings.TrimSpace(out))
	if readErr == nil && hasNonEmptyRefreshToken(raw, target == "codex") {
		if err := atomicWrite(filepath.Join(dir, name), raw); err != nil {
			return err
		}
	}
	// Canceled, empty, or partial logins must restore the previous working credentials.
	if err := a.syncAgentCredentialsLocked(); err != nil {
		return err
	}
	return readErr
}
