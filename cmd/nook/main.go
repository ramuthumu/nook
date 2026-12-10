package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	containerName = "nook"
	imageName     = "nook:local"
	defaultDir    = "/home/node/repos"
)

type Runner interface {
	Run(args []string, stdin io.Reader, stdout, stderr io.Writer) error
	Output(args []string) ([]byte, error)
}

type ContainerRunner struct{}

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

func getTTYDimensions() (int, int) {
	for _, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		var ws winsize
		_, _, err := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
		if err == 0 && ws.Row > 0 && ws.Col > 0 {
			return int(ws.Row), int(ws.Col)
		}
	}
	return 24, 80
}

func disableHostONLCR() func() {
	for _, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		var termios syscall.Termios
		_, _, err := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCGETA), uintptr(unsafe.Pointer(&termios)))
		if err == 0 {
			orig := termios
			// On Darwin, ONLCR is bit 1 (0x2) in Oflag.
			if (termios.Oflag & 0x2) != 0 {
				termios.Oflag &= ^uint64(0x2)
				_, _, setErr := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCSETA), uintptr(unsafe.Pointer(&termios)))
				if setErr == 0 {
					return func() {
						_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCSETA), uintptr(unsafe.Pointer(&orig)))
					}
				}
			}
		}
	}
	return func() {}
}

func extractNookTTY(args []string) string {
	for i := 1; i < len(args); i++ {
		if args[i-1] == "--env" && strings.HasPrefix(args[i], "NOOK_TTY=") {
			return strings.TrimPrefix(args[i], "NOOK_TTY=")
		}
	}
	return ""
}

func cleanupGuestTTY(ttyID string) {
	if ttyID == "" {
		return
	}
	_ = exec.Command(
		containerExecutable(), "exec", "--user", "1000:1000", containerName,
		"rm", "-f", "--", "/tmp/nook-tty-"+ttyID,
	).Run()
}

func wrapInTmux(session string, reset bool, dir string, command []string) []string {
	resetArg := "0"
	if reset {
		resetArg = "1"
	}
	script := `printf 'set -g status off\nset -g mouse on\nset -g history-limit 50000\nsource-file -q ~/.tmux.conf\n' > /tmp/nook-tmux.conf; ` +
		`if [ "$1" = "1" ]; then tmux -L "$2" kill-session -t "$2" 2>/dev/null || true; fi; ` +
		`sess="$2"; workdir="$3"; shift 3; exec tmux -u -f /tmp/nook-tmux.conf -L "$sess" new-session -A -s "$sess" -c "$workdir" -- "$@"`
	return append([]string{"sh", "-c", script, "nook-tmux", resetArg, session, dir}, command...)
}

func (ContainerRunner) Run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := exec.Command(containerExecutable(), args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if slices.Contains(args, "--tty") {
		cleanup := disableHostONLCR()
		defer cleanup()
	}
	ttyID := extractNookTTY(args)
	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, syscall.SIGWINCH)
	defer signal.Stop(sigCh)
	termCh := make(chan os.Signal, 2)
	if ttyID != "" {
		signal.Notify(termCh, syscall.SIGHUP, syscall.SIGTERM)
		defer signal.Stop(termCh)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var cleanupOnce sync.Once
	runCleanup := func() {
		cleanupOnce.Do(func() {
			cleanupGuestTTY(ttyID)
		})
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var resizeTimer *time.Timer
		var timerCh <-chan time.Time
		defer func() {
			if resizeTimer != nil {
				resizeTimer.Stop()
			}
		}()
		for {
			select {
			case <-done:
				return
			case <-termCh:
				runCleanup()
				if cmd.Process != nil {
					_ = cmd.Process.Signal(syscall.SIGTERM)
				}
			case <-sigCh:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(syscall.SIGWINCH)
				}
				if ttyID != "" {
					if resizeTimer == nil {
						resizeTimer = time.NewTimer(40 * time.Millisecond)
					} else {
						if !resizeTimer.Stop() {
							select {
							case <-resizeTimer.C:
							default:
							}
						}
						resizeTimer.Reset(40 * time.Millisecond)
					}
					timerCh = resizeTimer.C
				}
			case <-timerCh:
				timerCh = nil
				rows, cols := getTTYDimensions()
				_ = exec.Command(
					containerExecutable(), "exec", "--user", "1000:1000", containerName,
					"sh", "-c", `pts=$(cat "$1" 2>/dev/null) && [ -n "$pts" ] && stty rows "$2" cols "$3" < "$pts" 2>/dev/null || true`,
					"nook", "/tmp/nook-tty-"+ttyID, fmt.Sprintf("%d", rows), fmt.Sprintf("%d", cols),
				).Run()
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	wg.Wait()
	runCleanup()
	return err
}

func (ContainerRunner) Output(args []string) ([]byte, error) {
	cmd := exec.Command(containerExecutable(), args...)
	var out bytes.Buffer
	var errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return out.Bytes(), fmt.Errorf("%w: %s", err, strings.TrimSpace(errBuf.String()))
	}
	return out.Bytes(), nil
}

type App struct {
	OAuthClient *http.Client
	Runner      Runner
	RootDir     string
	VaultDir    string
	StateDir    string
	Keys        CredentialStore
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	IsTTY       func() bool
	Sleep       func(time.Duration)
}

func NewApp() *App {
	exe, err := os.Executable()
	root := "."
	if err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		root = filepath.Dir(filepath.Dir(exe))
		if filepath.Base(filepath.Dir(exe)) == "MacOS" {
			root = filepath.Join(root, "Resources")
		}
	}
	return &App{
		Runner:  ContainerRunner{},
		RootDir: root,
		Stdin:   os.Stdin,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		IsTTY: func() bool {
			inInfo, err1 := os.Stdin.Stat()
			outInfo, err2 := os.Stdout.Stat()
			if err1 != nil || err2 != nil {
				return false
			}
			return (inInfo.Mode()&os.ModeCharDevice) != 0 && (outInfo.Mode()&os.ModeCharDevice) != 0
		},
		Sleep: time.Sleep,
	}
}

func (a *App) Inspect() (map[string]any, error) {
	raw, err := a.Runner.Output([]string{"inspect", containerName})
	if err != nil {
		return nil, errors.New("Nook does not exist yet. Run `nook create`.")
	}
	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil || len(items) == 0 {
		return nil, errors.New("Nook does not exist yet. Run `nook create`.")
	}
	data := items[0]
	cfg, _ := data["configuration"].(map[string]any)
	labels, _ := cfg["labels"].(map[string]any)
	if labels["dev.nook.managed"] != "true" {
		return nil, errors.New("The container named nook was not created by this launcher")
	}
	if hasItems(cfg["mounts"]) || isTruthy(cfg["ssh"]) || hasItems(cfg["publishedSockets"]) {
		return nil, errors.New("Unexpected host sharing in Nook configuration; refusing to launch agents")
	}
	return data, nil
}

func hasItems(v any) bool {
	if v == nil {
		return false
	}
	if s, ok := v.([]any); ok {
		return len(s) > 0
	}
	if m, ok := v.(map[string]any); ok {
		return len(m) > 0
	}
	return true
}

func isTruthy(v any) bool {
	if v == nil {
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return hasItems(v)
}

func (a *App) Ensure() error {
	data, err := a.Inspect()
	if err != nil {
		return err
	}
	status, _ := data["status"].(map[string]any)
	if status["state"] != "running" {
		if err := a.Runner.Run([]string{"start", containerName}, nil, io.Discard, a.Stderr); err != nil {
			return err
		}
	}
	for range 30 {
		if _, err := a.Runner.Output([]string{"exec", containerName, "test", "-f", "/run/agent-vm-ready"}); err == nil {
			return nil
		}
		a.Sleep(200 * time.Millisecond)
	}
	return errors.New("Nook did not become ready. Check `container logs nook`.")
}

func (a *App) BuildExecArgs(command []string, directory string, root bool, capture bool) []string {
	return a.BuildExecArgsWithOptions(command, directory, root, capture, "", nil)
}

func (a *App) BuildExecArgsWithOptions(command []string, directory string, root bool, capture bool, groupID string, extraEnv []string) []string {
	user := "1000:1000"
	if groupID != "" && !root {
		user = "1000:" + groupID
	}
	home := "HOME=/home/node"
	if root {
		user = "0:0"
		home = "HOME=/root"
	}
	term := os.Getenv("TERM")
	if term == "" || term == "dumb" {
		if os.Getenv("TERM_PROGRAM") == "ghostty" {
			term = "xterm-ghostty"
		} else {
			term = "xterm-256color"
		}
	}
	args := []string{
		"exec", "--user", user, "--workdir", directory,
		"--env", home,
		"--env", "LANG=C.UTF-8",
		"--env", "LC_ALL=C.UTF-8",
		"--env", "TERM=" + term,
		"--env", "COLORTERM=truecolor",
	}
	for _, envKey := range []string{"TERM_PROGRAM", "TERM_PROGRAM_VERSION", "GHOSTTY_RESOURCES_DIR"} {
		if val := os.Getenv(envKey); val != "" {
			args = append(args, "--env", fmt.Sprintf("%s=%s", envKey, val))
		}
	}
	for _, kv := range extraEnv {
		args = append(args, "--env", kv)
	}
	isTTY := !capture && a.IsTTY != nil && a.IsTTY()
	ttyID := ""
	if !capture {
		args = append(args, "--interactive")
		if isTTY {
			ttyID = fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
			args = append(args, "--tty")
			rows, cols := getTTYDimensions()
			args = append(args, "--env", fmt.Sprintf("LINES=%d", rows))
			args = append(args, "--env", fmt.Sprintf("COLUMNS=%d", cols))
			args = append(args, "--env", "NOOK_TTY="+ttyID)
		}
	}
	args = append(args, containerName)
	if !root {
		args = append(args, "setpriv", "--no-new-privs")
	}
	if isTTY {
		args = append(args, "sh", "-c", `if [ -t 0 ]; then if [ -n "$NOOK_TTY" ]; then tty > "/tmp/nook-tty-$NOOK_TTY" 2>/dev/null || true; fi; if [ -n "$LINES" ] && [ -n "$COLUMNS" ]; then stty rows "$LINES" cols "$COLUMNS" 2>/dev/null || true; fi; stty iutf8 hupcl 2>/dev/null || true; fi; infocmp "$TERM" >/dev/null 2>&1 || export TERM=xterm-256color; unset LINES COLUMNS NOOK_TTY; exec "$@"`, "nook-runner")
	}
	args = append(args, command...)
	return args
}

func (a *App) Execute(command []string, directory string, root bool, capture bool) (string, error) {
	return a.ExecuteWithOptions(command, directory, root, capture, "", nil)
}

func (a *App) ExecuteWithOptions(command []string, directory string, root bool, capture bool, groupID string, extraEnv []string) (string, error) {
	if directory == "" {
		directory = defaultDir
	}
	args := a.BuildExecArgsWithOptions(command, directory, root, capture, groupID, extraEnv)
	if capture {
		out, err := a.Runner.Output(args)
		return string(out), err
	}
	err := a.Runner.Run(args, a.Stdin, a.Stdout, a.Stderr)
	return "", err
}

func DisplayNetworkMode(stored string) string {
	switch strings.TrimSpace(stored) {
	case "blocked":
		return "internet"
	case "lan-only":
		return "lan"
	case "lan":
		return "lan+"
	default:
		return strings.TrimSpace(stored)
	}
}

func StoredNetworkMode(choice string) (string, bool) {
	modes := map[string]string{
		"lan":      "lan-only",
		"lan+":     "lan",
		"lanplus":  "lan",
		"internet": "blocked",
		"lan-only": "lan-only",
	}
	mode, ok := modes[choice]
	return mode, ok
}

func ValidateGuestRepoPath(guest string) error {
	if !strings.HasPrefix(guest, "/home/node/repos/") || strings.Contains(guest, ":") {
		return errors.New("VM transfer path must be under /home/node/repos/")
	}
	for _, part := range strings.Split(guest, "/") {
		if part == ".." {
			return errors.New("VM transfer path must be under /home/node/repos/")
		}
	}
	return nil
}

type StatusSummary struct {
	State   string   `json:"state"`
	Network string   `json:"network"`
	Repos   []string `json:"repos"`
}

func (a *App) Summary() StatusSummary {
	data, err := a.Inspect()
	if err != nil {
		return StatusSummary{State: "missing", Network: "lan", Repos: []string{}}
	}
	status, _ := data["status"].(map[string]any)
	state, _ := status["state"].(string)
	if state == "" {
		state = "stopped"
	}
	summary := StatusSummary{State: state, Network: "lan", Repos: []string{}}
	if state == "running" {
		out, err := a.Execute([]string{"sh", "-c", `if [ -f /etc/nook-network ]; then cat /etc/nook-network; else printf "%s\n" "$AGENT_VM_LAN"; fi`}, defaultDir, false, true)
		if err == nil {
			summary.Network = DisplayNetworkMode(out)
		}
		repoOut, err := a.Execute([]string{"sh", "-c", `find /home/node/repos -mindepth 1 -maxdepth 1 -printf '%f\n' 2>/dev/null | sort`}, defaultDir, false, true)
		if err == nil {
			for _, line := range strings.Split(strings.TrimSpace(repoOut), "\n") {
				if line != "" {
					summary.Repos = append(summary.Repos, line)
				}
			}
		}
	}
	return summary
}

func (a *App) buildImage(args []string) error {
	for _, arg := range args {
		switch strings.SplitN(arg, "=", 2)[0] {
		case "--arch", "--os", "--platform":
			return errors.New("nook build targets linux/arm64 automatically")
		}
	}
	buildArgs := append([]string{"build", "--platform", "linux/arm64", "--cpus", "4", "--memory", "4G", "--tag", imageName}, args...)
	buildArgs = append(buildArgs, a.RootDir)
	return a.Runner.Run(buildArgs, a.Stdin, a.Stdout, a.Stderr)
}

func (a *App) RunCLI(argv []string) (result error) {
	dir := defaultDir
	rest := argv
	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		switch {
		case rest[0] == "--dir":
			if len(rest) < 2 {
				return errors.New("Usage: nook [--dir PATH] COMMAND [ARGS...]")
			}
			dir = rest[1]
			rest = rest[2:]
		case strings.HasPrefix(rest[0], "--dir="):
			dir = strings.TrimPrefix(rest[0], "--dir=")
			rest = rest[1:]
		case rest[0] == "-h" || rest[0] == "--help":
			fmt.Fprintln(a.Stdout, "Usage: nook [--dir PATH] {setup,build,create,start,shell,codex,agy,pi,login,service,doctor,run,admin,network,update,status,stop,import,export} ...")
			return nil
		default:
			return fmt.Errorf("unknown flag: %s", rest[0])
		}
	}
	if len(rest) == 0 {
		return errors.New("Usage: nook [--dir PATH] {setup,build,create,start,shell,codex,agy,pi,login,service,doctor,run,admin,network,update,status,stop,import,export} ...")
	}
	cmd := rest[0]
	args := rest[1:]
	validCmds := []string{"setup", "build", "create", "start", "app", "shell", "codex", "agy", "pi", "login", "secret", "run", "admin", "network", "update", "status", "stop", "import", "export", "service", "gateway", "doctor"}
	if !slices.Contains(validCmds, cmd) {
		return fmt.Errorf("unknown command: %s", cmd)
	}

	switch cmd {
	case "service":
		return a.serviceCLI(args)
	case "gateway":
		if len(args) != 1 {
			return errors.New("Usage: nook gateway serve|stop")
		}
		if args[0] == "serve" {
			return a.serveGateway()
		}
		if args[0] == "stop" {
			return a.stopGateway()
		}
		return errors.New("Usage: nook gateway serve|stop")
	case "doctor":
		return a.doctor()
	case "secret":
		return errors.New("nook secret was retired; use `nook service add NAME URL --key-stdin`; legacy secrets.json files are not modified")

	case "app":
		if filepath.Base(a.RootDir) == "Resources" && filepath.Base(filepath.Dir(a.RootDir)) == "Contents" {
			return exec.Command("open", filepath.Dir(filepath.Dir(a.RootDir))).Run()
		}
		appBundle := filepath.Join(a.RootDir, "dist", "Nook.app")
		if _, err := os.Stat(appBundle); err == nil {
			openCmd := exec.Command("open", appBundle)
			return openCmd.Run()
		}
		binPath := filepath.Join(a.RootDir, "macos", "NookApp", ".build", "release", "NookApp")
		openCmd := exec.Command(binPath)
		return openCmd.Start()

	case "build":
		return a.buildImage(args)

	case "setup", "create":
		if len(args) > 0 {
			return fmt.Errorf("Usage: nook %s (4 CPUs, 6 GB RAM, LAN-only networking)", cmd)
		}
		unlock, err := a.lockState()
		if err != nil {
			return err
		}
		defer unlock()
		if _, err := a.Runner.Output([]string{"inspect", containerName}); err == nil {
			if cmd == "setup" {
				if err := a.Ensure(); err != nil {
					return err
				}
				fmt.Fprintln(a.Stdout, "Nook is ready. Use `nook shell` to open it.")
				return nil
			}
			return errors.New("Nook already exists; use `nook shell`. It will not be replaced.")
		}
		if cmd == "setup" {
			if _, err := a.Runner.Output([]string{"image", "inspect", imageName}); err != nil {
				fmt.Fprintln(a.Stdout, "Building the Nook ARM64 image. This can take a few minutes.")
				if err := a.buildImage(nil); err != nil {
					return fmt.Errorf("build Nook image: %w", err)
				}
			}
		}
		runArgs := []string{
			"run", "--detach", "--name", containerName, "--platform", "linux/arm64", "--cpus", "4", "--memory", "6G",
			"--label", "dev.nook.managed=true", "--cap-add", "NET_ADMIN", "--env", "AGENT_VM_LAN=lan-only", imageName,
		}
		if err := a.Runner.Run(runArgs, a.Stdin, a.Stdout, a.Stderr); err != nil {
			return err
		}
		if err := a.Ensure(); err != nil {
			return err
		}
		fmt.Fprintln(a.Stdout, "Nook is ready. Use `nook shell`, then clone repositories into ~/repos.")
		return nil

	case "status":
		if len(args) == 1 && args[0] == "--summary" {
			enc, err := json.Marshal(a.Summary())
			if err != nil {
				return err
			}
			fmt.Fprintln(a.Stdout, string(enc))
			return nil
		}
		data, err := a.Inspect()
		if err != nil {
			return err
		}
		enc, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(a.Stdout, string(enc))
		return nil

	case "start":
		return a.Ensure()

	case "stop":
		if err := a.stopGateway(); err != nil {
			return err
		}
		return a.Runner.Run([]string{"stop", containerName}, a.Stdin, a.Stdout, a.Stderr)

	case "network":
		if len(args) == 1 && (args[0] == "help" || args[0] == "--help") {
			fmt.Fprintln(a.Stdout, "lan       Private LAN + local DNS; public internet blocked\nlan+      LAN + internet (alias: lanplus)\ninternet  Internet; private-network destinations blocked\n\nRun `nook network` to show the active mode.")
			return nil
		}
		if err := a.Ensure(); err != nil {
			return err
		}
		if len(args) == 0 {
			out, err := a.Execute([]string{"sh", "-c", `if [ -f /etc/nook-network ]; then cat /etc/nook-network; else printf "%s\n" "$AGENT_VM_LAN"; fi`}, defaultDir, false, true)
			if err != nil {
				return err
			}
			fmt.Fprintln(a.Stdout, DisplayNetworkMode(out))
			return nil
		}
		if len(args) != 1 {
			return errors.New("Usage: nook network [lan|lan+|lanplus|internet|help]")
		}
		mode, ok := StoredNetworkMode(args[0])
		if !ok {
			return errors.New("Usage: nook network [lan|lan+|lanplus|internet|help]")
		}
		unlock, err := a.lockState()
		if err != nil {
			return err
		}
		defer unlock()
		if err := a.stopGateway(); err != nil {
			return err
		}
		_, err = a.Execute([]string{"sh", "-c", `printf "%s\n" "$1" > /etc/nook-network; /usr/local/sbin/agent-vm-boot --firewall-only`, "nook", mode}, defaultDir, true, false)
		if err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "Network policy: %s\n", args[0])
		return nil

	case "update":
		return a.updateCLI(args)

	case "import", "export":
		if err := a.Ensure(); err != nil {
			return err
		}
		if len(args) != 2 {
			return fmt.Errorf("Usage: nook %s SOURCE DESTINATION (one path is on your Mac; the other is inside Nook)", cmd)
		}
		rawHost := args[0]
		guest := args[1]
		if cmd == "export" {
			guest = args[0]
			rawHost = args[1]
		}
		guest = strings.TrimRight(guest, "/")
		if strings.HasPrefix(rawHost, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				rawHost = filepath.Join(home, rawHost[2:])
			}
		}
		hostPath, err := filepath.Abs(rawHost)
		if err != nil {
			return err
		}
		if err := ValidateGuestRepoPath(guest); err != nil {
			return err
		}
		if cmd == "import" {
			if _, err := os.Stat(hostPath); err != nil {
				return fmt.Errorf("Source does not exist: %s", hostPath)
			}
			if _, err := a.Execute([]string{"sh", "-c", `test ! -e "$1" && test ! -L "$1" && test "$(realpath -m -- "$1")" = "$1"`, "nook", guest}, defaultDir, false, false); err != nil {
				return err
			}
			if err := a.Runner.Run([]string{"copy", hostPath, fmt.Sprintf("%s:%s", containerName, guest)}, a.Stdin, a.Stdout, a.Stderr); err != nil {
				return err
			}
			_, err := a.Execute([]string{"chown", "-Rh", "1000:1000", guest}, defaultDir, true, false)
			return err
		}
		if _, err := os.Stat(hostPath); err == nil {
			return errors.New("Export destination already exists; choose a new directory")
		}
		return a.Runner.Run([]string{"copy", fmt.Sprintf("%s:%s", containerName, guest), hostPath}, a.Stdin, a.Stdout, a.Stderr)

	default:
		if err := a.Ensure(); err != nil {
			return err
		}
		var command []string
		groupID := ""
		switch cmd {
		case "login":
			if len(args) == 1 && args[0] == "sync" {
				if err := a.SyncAgentCredentials(); err != nil {
					return err
				}
				if a.keepRefreshEnabled() {
					fmt.Fprintln(a.Stdout, "Agent credentials synced to VM RAM (/run/nook-secrets); agy keeps its refresh token for in-VM refresh, codex stays stripped.")
				} else {
					fmt.Fprintln(a.Stdout, "Agent credentials synced to isolated VM RAM (/run/nook-secrets) with refresh tokens stripped.")
				}
				return nil
			}
			if len(args) >= 1 && args[0] == "keep-refresh" {
				if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
					return errors.New("Usage: nook login keep-refresh on|off")
				}
				if err := a.setKeepRefresh(args[1] == "on"); err != nil {
					return err
				}
				if err := a.SyncAgentCredentials(); err != nil {
					return err
				}
				fmt.Fprintf(a.Stdout, "In-VM agy refresh_token persistence: %s (codex tokens are always stripped)\n", args[1])
				return nil
			}
			if len(args) == 1 && args[0] == "pi" {
				command = []string{"pi", "auth", "login", "openai-codex", "--no-browser"}
				break
			}
			if len(args) != 1 || (args[0] != "codex" && args[0] != "agy") {
				return errors.New("Usage: nook login codex|agy|pi|sync|keep-refresh on|off")
			}
			unlock, err := lockDirectory(a.vaultDir())
			if err != nil {
				return err
			}
			defer unlock()
			if err := a.migrateLegacyCredentials(); err != nil {
				return err
			}
			if err := a.PrepareInteractiveLogin(args[0]); err != nil {
				return err
			}
			defer func() { result = errors.Join(result, a.EvacuateInteractiveLogin(args[0])) }()
			if args[0] == "codex" {
				command = []string{"codex", "login", "--device-auth"}
			} else {
				command = []string{"agy"}
			}
		case "shell":
			if a.keepRefreshEnabled() {
				if err := a.SyncAgentCredentials(); err != nil {
					return err
				}
			}
			reset := false
			if len(args) > 0 && args[0] == "--reset" {
				reset = true
				args = args[1:]
			}
			command = append([]string{"bash"}, args...)
			if len(args) == 0 && a.IsTTY != nil && a.IsTTY() {
				command = wrapInTmux("nook-shell", reset, dir, command)
			}
		case "run", "admin":
			if cmd == "admin" {
				unlock, err := a.lockState()
				if err != nil {
					return err
				}
				defer unlock()
				if err := a.stopGateway(); err != nil {
					return err
				}
			}
			if len(args) == 0 {
				return fmt.Errorf("Usage: nook %s COMMAND [ARGS...]", cmd)
			}
			command = args
		case "codex":
			if err := a.SyncAgentCredentials(); err != nil {
				return err
			}
			groupID = codexAuthGID
			command = []string{cmd}
			reset := false
			for len(args) > 0 {
				if args[0] == "--reset" {
					reset = true
					args = args[1:]
				} else if args[0] == "--vm-network" {
					command = append(command, "-c", "sandbox_workspace_write.network_access=true")
					args = args[1:]
				} else {
					break
				}
			}
			command = append(command, args...)
			if len(args) == 0 && a.IsTTY != nil && a.IsTTY() {
				command = wrapInTmux("nook-codex", reset, dir, command)
			}
		case "agy":
			if err := a.SyncAgentCredentials(); err != nil {
				return err
			}
			groupID = agyAuthGID
			fallthrough
		case "pi":
			reset := false
			if len(args) > 0 && args[0] == "--reset" {
				reset = true
				args = args[1:]
			}
			command = append([]string{cmd}, args...)
			if len(args) == 0 && a.IsTTY != nil && a.IsTTY() {
				command = wrapInTmux("nook-"+cmd, reset, dir, command)
			}
		default:
			command = append([]string{cmd}, args...)
		}

		var extraEnv []string
		var err error
		if cmd != "admin" {
			extraEnv, err = a.serviceEnvironment()
		}
		if err != nil {
			return err
		}

		_, err = a.ExecuteWithOptions(command, dir, cmd == "admin", false, groupID, extraEnv)
		return err
	}
}

func (a *App) updateCLI(args []string) error {
	const usage = "Usage: nook update [codex|agy|pi|all|help]"
	if len(args) > 1 {
		return errors.New(usage)
	}
	target := "all"
	if len(args) == 1 {
		target = args[0]
	}
	if target == "help" || target == "--help" || target == "-h" {
		fmt.Fprintln(a.Stdout, "Usage: nook update [codex|agy|pi|all]\n\nUpdates coding agents inside ~/.local/bin in the Nook VM (requires internet/lan+ network mode).")
		return nil
	}

	const (
		updateCodex = `npm install --global --ignore-scripts @openai/codex@latest && codex --version`
		updateAgy   = `curl -fsSL https://antigravity.google/cli/install.sh -o /tmp/install-agy.sh && bash /tmp/install-agy.sh --dir "$HOME/.local/bin" && rm -f /tmp/install-agy.sh && agy --version`
		updatePi    = `npm uninstall --global @mariozechner/pi-coding-agent >/dev/null 2>&1 || true; npm install --global --ignore-scripts @earendil-works/pi-coding-agent@latest && pi --version`
	)

	var script string
	switch target {
	case "codex":
		script = updateCodex
	case "agy":
		script = updateAgy
	case "pi":
		script = updatePi
	case "all":
		script = updateCodex + " && " + updateAgy + ` && if command -v pi >/dev/null 2>&1; then ` + updatePi + "; fi"
	default:
		return errors.New(usage)
	}

	if err := a.Ensure(); err != nil {
		return err
	}
	_, err := a.Execute([]string{"sh", "-c", script}, defaultDir, false, false)
	return err
}

func main() {
	app := NewApp()
	if err := app.RunCLI(os.Args[1:]); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Fprintf(os.Stderr, "nook: %v\n", err)
		os.Exit(1)
	}
}
