// Package e2e drives the panel in headless Chrome against a stateful fake
// headscale CLI, at a desktop and a phone viewport. Tests share one backend and
// one admin account, so they run in order in a single process.
package e2e

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
)

const (
	secretPath = "/e2e-0123456789abcdef0123456789abcdef"
	adminUser  = "admin"
	adminPass  = "e2e-password-123"
)

var (
	baseURL   string
	setupURL  string
	tempDir   string
	statePath string
	logPath   string
	recPath   string
	cfgPath   string
	pw        *playwright.Playwright
	browser   playwright.Browser
	panelCmd  *exec.Cmd
)

func TestMain(m *testing.M) {
	code, err := runMain(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e setup:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func runMain(m *testing.M) (int, error) {
	var err error
	tempDir, err = os.MkdirTemp("", "hsp-e2e-")
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(tempDir)
	statePath = filepath.Join(tempDir, "state.json")
	logPath = filepath.Join(tempDir, "cli.log")
	recPath = filepath.Join(tempDir, "extra-records.json")
	cfgPath = filepath.Join(tempDir, "headscale.yaml")

	if err := writeFixtures(); err != nil {
		return 1, err
	}
	bin := filepath.Join(tempDir, "headscale-panel")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = ".."
	if out, err := build.CombinedOutput(); err != nil {
		return 1, fmt.Errorf("go build: %v\n%s", err, out)
	}
	certPath, keyPath, err := writeCert()
	if err != nil {
		return 1, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 1, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	baseURL = fmt.Sprintf("https://127.0.0.1:%d", port)

	fakeDir := filepath.Join(tempDir, "fake")
	if err := os.Mkdir(fakeDir, 0o755); err != nil {
		return 1, err
	}
	fakeBin := filepath.Join(fakeDir, "headscale")
	fakeSource, err := filepath.Abs("fake_headscale.py")
	if err != nil {
		return 1, err
	}
	wrapper := "#!/usr/bin/env bash\nexec python3 " + fakeSource + " \"$@\"\n"
	if err := os.WriteFile(fakeBin, []byte(wrapper), 0o755); err != nil {
		return 1, err
	}

	panelLog := filepath.Join(tempDir, "panel.log")
	logFile, err := os.Create(panelLog)
	if err != nil {
		return 1, err
	}
	panelCmd = exec.Command(bin)
	panelCmd.Stdout = logFile
	panelCmd.Stderr = logFile
	panelCmd.Env = append(os.Environ(),
		"HP_LISTEN=127.0.0.1:"+fmt.Sprint(port),
		"HP_TLS_CERT="+certPath,
		"HP_TLS_KEY="+keyPath,
		"HP_PATH="+secretPath,
		"HP_STATE_DIR="+filepath.Join(tempDir, "state"),
		"HP_HEADSCALE_BIN="+fakeBin,
		"HP_HEADSCALE_CONFIG="+cfgPath,
		"HP_HEADSCALE_TIMEOUT=5s",
		"E2E_STATE="+statePath,
		"E2E_LOG="+logPath,
	)
	if err := panelCmd.Start(); err != nil {
		return 1, err
	}
	defer func() {
		_ = panelCmd.Process.Signal(syscall.SIGINT)
		done := make(chan struct{})
		go func() { _ = panelCmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = panelCmd.Process.Kill()
		}
	}()

	token, err := waitForSetupToken(panelLog)
	if err != nil {
		return 1, err
	}
	setupURL = baseURL + secretPath + "/setup?token=" + token

	if err := playwright.Install(&playwright.RunOptions{SkipInstallBrowsers: true}); err != nil {
		return 1, err
	}
	pw, err = playwright.Run()
	if err != nil {
		return 1, err
	}
	defer pw.Stop()
	browser, err = pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{Channel: new("chrome")})
	if err != nil {
		return 1, err
	}
	defer browser.Close()
	return m.Run(), nil
}
