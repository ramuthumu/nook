package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"testing"
	"time"
)

type fakeRunner struct {
	runCalls    [][]string
	outputCalls [][]string
	outputFn    func(args []string) ([]byte, error)
	runFn       func(args []string) error
}

func (f *fakeRunner) Run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	f.runCalls = append(f.runCalls, slices.Clone(args))
	if f.runFn != nil {
		return f.runFn(args)
	}
	return nil
}

func (f *fakeRunner) Output(args []string) ([]byte, error) {
	f.outputCalls = append(f.outputCalls, slices.Clone(args))
	if f.outputFn != nil {
		return f.outputFn(args)
	}
	return nil, nil
}

func validInspectJSON(overrides map[string]any, state string) []byte {
	cfg := map[string]any{
		"labels": map[string]any{"dev.nook.managed": "true"},
		"mounts": []any{},
		"ssh":    false,
	}
	for k, v := range overrides {
		cfg[k] = v
	}
	doc := []map[string]any{
		{
			"configuration": cfg,
			"status":        map[string]any{"state": state},
		},
	}
	b, _ := json.Marshal(doc)
	return b
}

func newTestApp(runner *fakeRunner) (*App, *bytes.Buffer, *bytes.Buffer) {
	var out, errBuf bytes.Buffer
	app := &App{
		Runner:   runner,
		RootDir:  "/tmp/nook",
		StateDir: os.TempDir() + "/nook-unit-unused",
		Stdin:    bytes.NewReader(nil),
		Stdout:   &out,
		Stderr:   &errBuf,
		IsTTY:    func() bool { return false },
		Sleep:    func(time.Duration) {},
	}
	return app, &out, &errBuf
}

func TestNetworkModeMapping(t *testing.T) {
	cases := []struct {
		choice string
		stored string
	}{
		{"lan", "lan-only"},
		{"lan+", "lan"},
		{"lanplus", "lan"},
		{"internet", "blocked"},
		{"lan-only", "lan-only"},
	}
	for _, tc := range cases {
		runner := &fakeRunner{
			outputFn: func(args []string) ([]byte, error) {
				if len(args) >= 2 && args[0] == "inspect" {
					return validInspectJSON(nil, "running"), nil
				}
				return nil, nil
			},
		}
		app, _, _ := newTestApp(runner)
		if err := app.RunCLI([]string{"network", tc.choice}); err != nil {
			t.Fatalf("choice %s failed: %v", tc.choice, err)
		}
		if len(runner.runCalls) != 1 {
			t.Fatalf("expected 1 run call, got %d", len(runner.runCalls))
		}
		call := runner.runCalls[0]
		if call[len(call)-1] != tc.stored {
			t.Fatalf("choice %s: expected stored %s, got %v", tc.choice, tc.stored, call)
		}
		if !slices.Contains(call, "0:0") {
			t.Fatalf("expected root user 0:0 in %v", call)
		}
	}
}

func TestNetworkHelpDoesNotStartVM(t *testing.T) {
	runner := &fakeRunner{}
	app, out, _ := newTestApp(runner)
	if err := app.RunCLI([]string{"network", "help"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(runner.outputCalls) != 0 || len(runner.runCalls) != 0 {
		t.Fatalf("expected no container calls for network help, got output=%v run=%v", runner.outputCalls, runner.runCalls)
	}
	if !bytes.Contains(out.Bytes(), []byte("lan+")) {
		t.Fatalf("expected help output to mention lan+, got %s", out.String())
	}
}

func TestRefusesUnexpectedHostSharing(t *testing.T) {
	badConfigs := []map[string]any{
		{"mounts": []any{map[string]any{"source": "/Users/user"}}},
		{"ssh": true},
		{"publishedSockets": []any{map[string]any{"source": "docker.sock"}}},
		{"labels": map[string]any{}},
	}
	for _, change := range badConfigs {
		runner := &fakeRunner{
			outputFn: func(args []string) ([]byte, error) {
				return validInspectJSON(change, "running"), nil
			},
		}
		app, _, _ := newTestApp(runner)
		if _, err := app.Inspect(); err == nil {
			t.Fatalf("expected Inspect to reject config %v", change)
		}
	}
}

func TestRunningMachineDoesNotRestart(t *testing.T) {
	runner := &fakeRunner{
		outputFn: func(args []string) ([]byte, error) {
			if args[0] == "inspect" {
				return validInspectJSON(nil, "running"), nil
			}
			return nil, nil
		},
	}
	app, _, _ := newTestApp(runner)
	if err := app.Ensure(); err != nil {
		t.Fatalf("Ensure failed: %v", err)
	}
	if len(runner.runCalls) != 0 {
		t.Fatalf("expected running VM not to call start, got %v", runner.runCalls)
	}
}

func TestAgentCommandsRunUnprivilegedWithoutShellInterpolation(t *testing.T) {
	runner := &fakeRunner{}
	app, _, _ := newTestApp(runner)
	_, err := app.Execute([]string{"codex", "$(touch /tmp/nope)"}, "/home/node/repos", false, true)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if len(runner.outputCalls) != 1 {
		t.Fatalf("expected 1 output call, got %d", len(runner.outputCalls))
	}
	cmd := runner.outputCalls[0]
	userIdx := slices.Index(cmd, "--user")
	if userIdx == -1 || cmd[userIdx+1] != "1000:1000" {
		t.Fatalf("expected --user 1000:1000 in %v", cmd)
	}
	wantTail := []string{"setpriv", "--no-new-privs", "codex", "$(touch /tmp/nope)"}
	if !slices.Equal(cmd[len(cmd)-4:], wantTail) {
		t.Fatalf("expected tail %v, got %v", wantTail, cmd[len(cmd)-4:])
	}
}

func TestValidateGuestRepoPath(t *testing.T) {
	if err := ValidateGuestRepoPath("/home/node/repos/my-app"); err != nil {
		t.Fatalf("expected valid path, got %v", err)
	}
	for _, invalid := range []string{"/home/node", "/home/node/repos/../secret", "/home/node/repos/a:b", "/etc/passwd"} {
		if err := ValidateGuestRepoPath(invalid); err == nil {
			t.Fatalf("expected invalid path %s to fail", invalid)
		}
	}
}

func TestStripRefreshTokens(t *testing.T) {
	codexRaw := []byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"acc-123","refresh_token":"rt-secret-999","account_id":"acct-1"}}`)
	strippedCodex, hadRefresh, err := StripCodexRefreshToken(codexRaw)
	if err != nil || !hadRefresh {
		t.Fatalf("StripCodexRefreshToken failed: hadRefresh=%v err=%v", hadRefresh, err)
	}
	if bytes.Contains(strippedCodex, []byte("rt-secret-999")) {
		t.Fatalf("expected refresh_token to be stripped, got %s", string(strippedCodex))
	}
	if !bytes.Contains(strippedCodex, []byte("acc-123")) {
		t.Fatalf("expected access_token to be preserved, got %s", string(strippedCodex))
	}

	agyRaw := []byte(`{"token":{"access_token":"ya29.test","refresh_token":"1//0g-secret","token_type":"Bearer"}}`)
	strippedAgy, hadAgyRefresh, err := StripAgyRefreshToken(agyRaw)
	if err != nil || !hadAgyRefresh {
		t.Fatalf("StripAgyRefreshToken failed: hadRefresh=%v err=%v", hadAgyRefresh, err)
	}
	if bytes.Contains(strippedAgy, []byte("1//0g-secret")) {
		t.Fatalf("expected agy refresh_token to be stripped, got %s", string(strippedAgy))
	}
	if !bytes.Contains(strippedAgy, []byte("ya29.test")) {
		t.Fatalf("expected agy access_token to be preserved, got %s", string(strippedAgy))
	}
}

func TestAgentGroupCompartmentation(t *testing.T) {
	app, _, _ := newTestApp(&fakeRunner{})
	codexArgs := app.BuildExecArgsWithOptions([]string{"codex"}, "/home/node/repos", false, false, codexAuthGID, nil)
	userIdx := slices.Index(codexArgs, "--user")
	if userIdx == -1 || codexArgs[userIdx+1] != "1000:1001" {
		t.Fatalf("expected codex to run as 1000:1001, got %v", codexArgs)
	}

	agyArgs := app.BuildExecArgsWithOptions([]string{"agy"}, "/home/node/repos", false, false, agyAuthGID, nil)
	userIdx = slices.Index(agyArgs, "--user")
	if userIdx == -1 || agyArgs[userIdx+1] != "1000:1002" {
		t.Fatalf("expected agy to run as 1000:1002, got %v", agyArgs)
	}

	shellArgs := app.BuildExecArgsWithOptions([]string{"bash"}, "/home/node/repos", false, false, "", nil)
	userIdx = slices.Index(shellArgs, "--user")
	if userIdx == -1 || shellArgs[userIdx+1] != "1000:1000" {
		t.Fatalf("expected shell to run as 1000:1000, got %v", shellArgs)
	}
}

func TestCodexVMNetworkOptIn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("NOOK_VAULT_DIR", "")
	runner := &fakeRunner{
		outputFn: func(args []string) ([]byte, error) {
			if args[0] == "inspect" {
				return validInspectJSON(nil, "running"), nil
			}
			return nil, nil
		},
	}
	app, _, _ := newTestApp(runner)
	app.StateDir = t.TempDir()
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"codex", "resume", "--last"}, []string{"codex", "resume", "--last"}},
		{[]string{"codex", "--vm-network", "resume", "--last"}, []string{"codex", "-c", "sandbox_workspace_write.network_access=true", "resume", "--last"}},
	} {
		if err := app.RunCLI(tc.args); err != nil {
			t.Fatal(err)
		}
		call := runner.runCalls[len(runner.runCalls)-1]
		if !slices.Equal(call[len(call)-len(tc.want):], tc.want) {
			t.Fatalf("launch %v: expected command ending in %v, got %v", tc.args, tc.want, call)
		}
	}
}

func TestPiLaunchAndDeviceLogin(t *testing.T) {
	runner := &fakeRunner{
		outputFn: func(args []string) ([]byte, error) {
			if args[0] == "inspect" {
				return validInspectJSON(nil, "running"), nil
			}
			return nil, nil
		},
	}
	app, _, _ := newTestApp(runner)
	app.StateDir = t.TempDir()
	for _, tc := range []struct {
		args []string
		tty  bool
		want []string
	}{
		{[]string{"pi", "--version"}, false, []string{"pi", "--version"}},
		{[]string{"pi", "--reset"}, true, []string{"nook-tmux", "1", "nook-pi", defaultDir, "pi"}},
		{[]string{"login", "pi"}, true, []string{"pi", "auth", "login", "openai-codex", "--no-browser"}},
	} {
		app.IsTTY = func() bool { return tc.tty }
		if err := app.RunCLI(tc.args); err != nil {
			t.Fatal(err)
		}
		call := runner.runCalls[len(runner.runCalls)-1]
		if len(call) < len(tc.want) || !slices.Equal(call[len(call)-len(tc.want):], tc.want) {
			t.Fatalf("launch %v: expected command ending in %v, got %v", tc.args, tc.want, call)
		}
	}
}

func TestUpdateHelpAndValidationDoNotStartVM(t *testing.T) {
	runner := &fakeRunner{}
	app, out, _ := newTestApp(runner)
	if err := app.RunCLI([]string{"update", "help"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(runner.outputCalls) != 0 || len(runner.runCalls) != 0 {
		t.Fatalf("expected no container calls for update help, got output=%v run=%v", runner.outputCalls, runner.runCalls)
	}
	if !bytes.Contains(out.Bytes(), []byte("codex|agy|pi|all")) {
		t.Fatalf("expected help output to mention targets, got %s", out.String())
	}

	if err := app.RunCLI([]string{"update", "invalid"}); err == nil {
		t.Fatal("expected invalid update target to fail")
	}
	if len(runner.outputCalls) != 0 || len(runner.runCalls) != 0 {
		t.Fatalf("expected no container calls for invalid update target, got output=%v run=%v", runner.outputCalls, runner.runCalls)
	}
}

func TestUpdateRunsUnprivileged(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"update", "codex"}, "@openai/codex@latest"},
		{[]string{"update", "agy"}, "install-agy.sh"},
		{[]string{"update", "pi"}, "@earendil-works/pi-coding-agent@latest"},
		{[]string{"update"}, "@openai/codex@latest"},
	}
	for _, tc := range cases {
		runner := &fakeRunner{
			outputFn: func(args []string) ([]byte, error) {
				if len(args) >= 2 && args[0] == "inspect" {
					return validInspectJSON(nil, "running"), nil
				}
				return nil, nil
			},
		}
		app, _, _ := newTestApp(runner)
		if err := app.RunCLI(tc.args); err != nil {
			t.Fatalf("args %v failed: %v", tc.args, err)
		}
		if len(runner.runCalls) != 1 {
			t.Fatalf("args %v: expected 1 run call, got %d", tc.args, len(runner.runCalls))
		}
		call := runner.runCalls[0]
		userIdx := slices.Index(call, "--user")
		if userIdx == -1 || call[userIdx+1] != "1000:1000" {
			t.Fatalf("args %v: expected --user 1000:1000 in %v", tc.args, call)
		}
		if !strings.Contains(call[len(call)-1], tc.want) {
			t.Fatalf("args %v: expected command to contain %q, got %q", tc.args, tc.want, call[len(call)-1])
		}
	}
}

func stagedSecrets(script string) map[string]string {
	out := map[string]string{}
	re := regexp.MustCompile(`printf '%s' '([A-Za-z0-9+/=]+)' \| base64 -d > (\S+)`)
	for _, m := range re.FindAllStringSubmatch(script, -1) {
		if b, err := base64.StdEncoding.DecodeString(m[1]); err == nil {
			out[m[2]] = string(b)
		}
	}
	return out
}

func TestKeepRefreshAppliesToAgyOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("NOOK_VAULT_DIR", "")
	t.Setenv("NOOK_KEEP_REFRESH", "")
	state := t.TempDir()
	runner := &fakeRunner{
		outputFn: func(args []string) ([]byte, error) {
			if len(args) >= 2 && args[0] == "inspect" {
				return validInspectJSON(nil, "running"), nil
			}
			return nil, nil
		},
	}
	app, _, _ := newTestApp(runner)
	app.StateDir = state

	if err := atomicWrite(filepath.Join(state, "vault", "agy-oauth.json"), []byte(`{"token":{"access_token":"ya29.test","refresh_token":"1//0g-keep-me","token_type":"Bearer","expiry":"2099-01-01T00:00:00Z"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(filepath.Join(state, "vault", "codex-auth.json"), futureAuth("rt-codex-rotating")); err != nil {
		t.Fatal(err)
	}
	if !app.keepRefreshEnabled() {
		t.Fatal("expected keepRefreshEnabled() to default to true")
	}
	if err := app.RunCLI([]string{"login", "sync"}); err != nil {
		t.Fatalf("login sync failed: %v", err)
	}
	if len(runner.outputCalls) == 0 {
		t.Fatal("expected SyncAgentCredentials to stage credentials")
	}
	last := runner.outputCalls[len(runner.outputCalls)-1]
	script := last[len(last)-1]
	secrets := stagedSecrets(script)

	if !strings.Contains(secrets[vmSecretAgyPath], "1//0g-keep-me") {
		t.Fatalf("expected agy refresh token to be staged by default, got %q", secrets[vmSecretAgyPath])
	}
	if !strings.Contains(script, "chown -R 1000:1000 /run/nook-secrets/agy") {
		t.Fatalf("expected agy secrets owned by 1000:1000 in %q", script)
	}
	codex, ok := secrets[vmSecretCodexPath]
	if !ok {
		t.Fatal("expected codex credentials to be staged")
	}
	if strings.Contains(codex, "rt-codex-rotating") {
		t.Fatal("codex refresh token must never be staged; it rotates on use")
	}
	if !strings.Contains(script, "chown -R 0:"+codexAuthGID+" /run/nook-secrets/codex") {
		t.Fatalf("expected codex secrets to stay group-isolated in %q", script)
	}

	if err := app.RunCLI([]string{"login", "keep-refresh", "off"}); err != nil {
		t.Fatalf("keep-refresh off failed: %v", err)
	}
	if app.keepRefreshEnabled() {
		t.Fatal("expected keepRefreshEnabled() to be false after keep-refresh off")
	}
	last = runner.outputCalls[len(runner.outputCalls)-1]
	script = last[len(last)-1]
	secrets = stagedSecrets(script)
	if strings.Contains(secrets[vmSecretAgyPath], "1//0g-keep-me") {
		t.Fatalf("expected agy refresh token to be stripped when keep-refresh off, got %q", secrets[vmSecretAgyPath])
	}
	if !strings.Contains(script, "chown -R 0:"+agyAuthGID+" /run/nook-secrets/agy") {
		t.Fatalf("expected agy secrets group-isolated when keep-refresh off in %q", script)
	}

	if err := app.RunCLI([]string{"login", "keep-refresh", "on"}); err != nil {
		t.Fatalf("keep-refresh on failed: %v", err)
	}
	if !app.keepRefreshEnabled() {
		t.Fatal("expected keepRefreshEnabled() to be true after keep-refresh on")
	}
}

func TestReadGuestFileIsBoundedAndUnprivileged(t *testing.T) {
	runner := &fakeRunner{}
	app, _, _ := newTestApp(runner)
	if _, err := app.readGuestFile(vmAgyAuthPath); err != nil {
		t.Fatal(err)
	}
	call := runner.outputCalls[0]
	if call[slices.Index(call, "--user")+1] != "1000:1000" {
		t.Fatalf("expected unprivileged read, got %v", call)
	}
	joined := strings.Join(call, " ")
	for _, want := range []string{"test ! -L", "head -c 65536", vmAgyAuthPath} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in %v", want, call)
		}
	}
}

func TestTTYExecSetsNookTTYAndUnsetsStaticDimensions(t *testing.T) {
	app, _, _ := newTestApp(&fakeRunner{})
	app.IsTTY = func() bool { return true }
	args := app.BuildExecArgsWithOptions([]string{"agy", "--help"}, "/home/node/repos", false, false, agyAuthGID, nil)

	ttyID := extractNookTTY(args)
	if ttyID == "" {
		t.Fatalf("expected NOOK_TTY env in args: %v", args)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "unset LINES COLUMNS NOOK_TTY") {
		t.Fatalf("expected inline runner to unset LINES/COLUMNS/NOOK_TTY in %v", args)
	}
	if !slices.Equal(args[len(args)-2:], []string{"agy", "--help"}) {
		t.Fatalf("expected original command preserved at tail, got %v", args)
	}
}

func TestInteractiveSessionsUseTmuxAndResetFlag(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("NOOK_VAULT_DIR", "")

	newRunningApp := func(isTTY bool) (*App, *fakeRunner) {
		runner := &fakeRunner{
			outputFn: func(args []string) ([]byte, error) {
				if len(args) > 0 && args[0] == "inspect" {
					return validInspectJSON(nil, "running"), nil
				}
				return nil, nil
			},
		}
		app, _, _ := newTestApp(runner)
		app.StateDir = t.TempDir()
		app.IsTTY = func() bool { return isTTY }
		return app, runner
	}

	// Interactive TTY sessions wrap in dedicated tmux sessions.
	for _, tc := range []struct {
		argv        []string
		wantSession string
		wantReset   string
		wantTail    []string
	}{
		{[]string{"shell"}, "nook-shell", "0", []string{"bash"}},
		{[]string{"agy"}, "nook-agy", "0", []string{"agy"}},
		{[]string{"agy", "--reset"}, "nook-agy", "1", []string{"agy"}},
		{[]string{"codex"}, "nook-codex", "0", []string{"codex"}},
		{[]string{"codex", "--reset", "--vm-network"}, "nook-codex", "1", []string{"codex", "-c", "sandbox_workspace_write.network_access=true"}},
		{[]string{"codex", "--vm-network", "--reset"}, "nook-codex", "1", []string{"codex", "-c", "sandbox_workspace_write.network_access=true"}},
	} {
		app, runner := newRunningApp(true)
		if err := app.RunCLI(tc.argv); err != nil {
			t.Fatalf("%v failed: %v", tc.argv, err)
		}
		call := runner.runCalls[len(runner.runCalls)-1]
		joined := strings.Join(call, " ")
		if !strings.Contains(joined, "new-session -A -s") || !strings.Contains(joined, tc.wantSession) {
			t.Fatalf("%v: expected tmux session %s in %v", tc.argv, tc.wantSession, call)
		}
		// Check resetArg ("0" or "1") followed by session name and defaultDir right before tail command.
		tailStart := len(call) - len(tc.wantTail)
		if !slices.Equal(call[tailStart:], tc.wantTail) {
			t.Fatalf("%v: expected tail %v, got %v", tc.argv, tc.wantTail, call[tailStart:])
		}
		if call[tailStart-3] != tc.wantReset || call[tailStart-2] != tc.wantSession {
			t.Fatalf("%v: expected reset=%s session=%s before dir/tail, got %v", tc.argv, tc.wantReset, tc.wantSession, call)
		}
	}

	// Subcommands and non-TTY invocations run directly without tmux.
	for _, tc := range []struct {
		isTTY    bool
		argv     []string
		wantTail []string
	}{
		{true, []string{"codex", "resume", "--last"}, []string{"codex", "resume", "--last"}},
		{false, []string{"agy"}, []string{"agy"}},
	} {
		app, runner := newRunningApp(tc.isTTY)
		if err := app.RunCLI(tc.argv); err != nil {
			t.Fatalf("%v failed: %v", tc.argv, err)
		}
		call := runner.runCalls[len(runner.runCalls)-1]
		if strings.Contains(strings.Join(call, " "), "new-session") {
			t.Fatalf("%v (tty=%v): expected no tmux wrapper, got %v", tc.argv, tc.isTTY, call)
		}
		if !slices.Equal(call[len(call)-len(tc.wantTail):], tc.wantTail) {
			t.Fatalf("%v: expected tail %v, got %v", tc.argv, tc.wantTail, call)
		}
	}
}
