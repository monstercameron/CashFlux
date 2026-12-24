// SPDX-License-Identifier: MIT

package deploy_test

import (
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
	const own = "CASHFLUX_DOMAIN=money.example.test\nCASHFLUX_SERVER_TRUSTED_PROXIES=\n"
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
		if !strings.Contains(printed, "CASHFLUX_SERVER_TRUSTED_PROXIES is empty") {
			t.Errorf("mode %o: no hint about the empty proxy setting in %q", mode, printed)
		}
	}
}

// The compose stack always has Caddy in front of the server, so the template names its
// network, and the server's own port stays inside that network.
func TestSelfHostTemplateTrustsTheBundledProxy(t *testing.T) {
	data, err := os.ReadFile("../../deploy/cashflux-server.env.example")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^CASHFLUX_SERVER_TRUSTED_PROXIES=(\S+)\s*$`).FindSubmatch(data)
	if m == nil {
		t.Fatal("the template names no trusted proxy")
	}
	bridge := netip.MustParseAddr("172.20.0.3")
	trusted := false
	for _, part := range strings.Split(string(m[1]), ",") {
		p, err := netip.ParsePrefix(part)
		if err != nil {
			t.Fatalf("trusted proxy %q: %v", part, err)
		}
		if p.Bits() < 8 {
			t.Errorf("trusted proxy range %s is too wide", p)
		}
		trusted = trusted || p.Contains(bridge)
	}
	if !trusted {
		t.Errorf("%s does not hold a Docker bridge address", m[1])
	}

	compose, err := os.ReadFile("../../docker-compose.selfhost.yml")
	if err != nil {
		t.Fatal(err)
	}
	server, _, ok := strings.Cut(string(compose), "\n  caddy:")
	if !ok {
		t.Fatal("the compose file has no caddy service after the server")
	}
	if strings.Contains(server, "ports:") {
		t.Error("the compose file publishes the server's own port")
	}
}
