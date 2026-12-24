// SPDX-License-Identifier: MIT

package deploy_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// install runs the installer with stand-ins for the programs that would change the machine. It returns
// what it printed and the env file.
func install(t *testing.T, dir string) (printed, env string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the installer is for Linux")
	}
	tools := t.TempDir()
	for name, script := range map[string]string{
		"id":     "echo 0",
		"git":    ":",
		"docker": `case "$*" in *rotate-token*) echo "token: made-up"; echo "sha256: ` + strings.Repeat("ab", 32) + `";; esac`,
	} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "sh", "-c", `umask 022 && exec sh ../../deploy/install.sh`)
	cmd.Env = append(os.Environ(), "PATH="+tools+string(os.PathListSeparator)+os.Getenv("PATH"), "CASHFLUX_INSTALL_DIR="+dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(dir, "deploy", "cashflux-server.env"))
	if err != nil {
		t.Fatal(err)
	}
	return string(out), string(data)
}

func checkout(t *testing.T) (dir, envFile string) {
	t.Helper()
	dir = t.TempDir()
	example, err := os.ReadFile("../../deploy/cashflux-server.env.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{".git", "deploy"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "deploy", "cashflux-server.env.example"), example, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, filepath.Join(dir, "deploy", "cashflux-server.env")
}

func TestTheInstallerKeepsTheKeysToRoot(t *testing.T) {
	dir, envFile := checkout(t)
	printed, env := install(t, dir)
	info, err := os.Stat(envFile)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the env file has mode %o", mode)
	}
	if strings.Contains(env, "=replace-with-") {
		t.Errorf("a value was not filled in:\n%s", env)
	}
	if !strings.Contains(env, "\nCASHFLUX_SERVER_TRUSTED_PROXIES=172.16.0.0/12\n") {
		t.Error("the server does not know the proxy in front of it")
	}
	if strings.Contains(printed, "made-up") {
		t.Errorf("the installer printed the one-time token to stdout:\n%s", printed)
	}
	tokenFile := filepath.Join(dir, "deploy", "cashflux-initial-token.txt")
	if !strings.Contains(printed, tokenFile) {
		t.Errorf("the installer did not say where to read the token file %s:\n%s", tokenFile, printed)
	}
	tInfo, err := os.Stat(tokenFile)
	if err != nil {
		t.Fatalf("token file missing: %v", err)
	}
	if mode := tInfo.Mode().Perm(); mode != 0o600 {
		t.Errorf("the token file has mode %o", mode)
	}
	tokenData, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tokenData), "made-up") {
		t.Errorf("the token file did not hold the generated token: %q", string(tokenData))
	}
}

func TestCloudInitKeepsSetupLogPrivateAndPointsToTokenFile(t *testing.T) {
	raw, err := os.ReadFile("../../deploy/cloud-init.yml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "umask 077; tee /var/log/cashflux-install.log") {
		t.Error("cloud-init does not create /var/log/cashflux-install.log with umask 077")
	}
	if !strings.Contains(text, "/opt/cashflux/deploy/cashflux-initial-token.txt") {
		t.Error("cloud-init final_message does not point to /opt/cashflux/deploy/cashflux-initial-token.txt")
	}
	if strings.Contains(text, "Token + next steps logged to /var/log/cashflux-install.log") {
		t.Error("cloud-init still tells the operator to read the token from the install log")
	}
}

func TestTheInstallerLeavesAnEnvFileAsItIs(t *testing.T) {
	dir, envFile := checkout(t)
	const own = "CASHFLUX_DOMAIN=money.example.test\n"
	for mode, warns := range map[os.FileMode]bool{0o644: true, 0o600: false} {
		if err := os.WriteFile(envFile, []byte(own), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(envFile, mode); err != nil {
			t.Fatal(err)
		}
		printed, env := install(t, dir)
		info, err := os.Stat(envFile)
		if err != nil {
			t.Fatal(err)
		}
		if env != own || info.Mode().Perm() != mode {
			t.Errorf("mode %o: the file is now %q with mode %o", mode, env, info.Mode().Perm())
		}
		if strings.Contains(printed, "chmod 600 "+envFile) != warns {
			t.Errorf("mode %o: printed %q", mode, printed)
		}
	}
}
