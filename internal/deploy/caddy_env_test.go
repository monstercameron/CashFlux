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

func TestSelfHostCaddyReadsOnlyItsOwnEnvFile(t *testing.T) {
	composeRaw, err := os.ReadFile("../../docker-compose.selfhost.yml")
	if err != nil {
		t.Fatalf("read docker-compose.selfhost.yml: %v", err)
	}
	compose := string(composeRaw)
	idx := strings.Index(compose, "\n  caddy:\n")
	if idx < 0 {
		t.Fatal("docker-compose.selfhost.yml missing caddy service")
	}
	caddyBlock := compose[idx:]
	if end := strings.Index(caddyBlock, "\nvolumes:\n"); end >= 0 {
		caddyBlock = caddyBlock[:end]
	}
	if strings.Contains(caddyBlock, "cashflux-server.env") {
		t.Fatal("caddy service must not load deploy/cashflux-server.env")
	}
	if !strings.Contains(caddyBlock, "./deploy/caddy.env") {
		t.Fatal("caddy service must load ./deploy/caddy.env")
	}

	exampleRaw, err := os.ReadFile("../../deploy/caddy.env.example")
	if err != nil {
		t.Fatalf("read deploy/caddy.env.example: %v", err)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(exampleRaw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("unexpected non-assignment line in deploy/caddy.env.example: %q", line)
		}
		if key != "CASHFLUX_DOMAIN" && key != "CASHFLUX_TLS_EMAIL" {
			t.Fatalf("deploy/caddy.env.example should contain only CASHFLUX_DOMAIN and CASHFLUX_TLS_EMAIL, got %q", key)
		}
		seen[key] = true
	}
	if !seen["CASHFLUX_DOMAIN"] || !seen["CASHFLUX_TLS_EMAIL"] {
		t.Fatalf("deploy/caddy.env.example must define both CASHFLUX_DOMAIN and CASHFLUX_TLS_EMAIL, got %v", seen)
	}

	for _, ignorePath := range []string{"../../.gitignore", "../../.dockerignore"} {
		raw, err := os.ReadFile(ignorePath)
		if err != nil {
			t.Fatalf("read %s: %v", ignorePath, err)
		}
		if !strings.Contains(string(raw), "deploy/caddy.env") {
			t.Fatalf("%s missing deploy/caddy.env", ignorePath)
		}
	}
}

func TestSelfHostInstallWritesCaddyEnvWithoutServerSecrets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("deploy/install.sh targets POSIX sh on Linux")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	scriptSrc, err := os.ReadFile("../../deploy/install.sh")
	if err != nil {
		t.Fatalf("read deploy/install.sh: %v", err)
	}
	serverExample, err := os.ReadFile("../../deploy/cashflux-server.env.example")
	if err != nil {
		t.Fatalf("read deploy/cashflux-server.env.example: %v", err)
	}
	caddyExample, err := os.ReadFile("../../deploy/caddy.env.example")
	if err != nil {
		t.Fatalf("read deploy/caddy.env.example: %v", err)
	}

	runInstall := func(t *testing.T, existingServerEnv string) (string, string) {
		t.Helper()
		root := t.TempDir()
		binDir := filepath.Join(root, "bin")
		installDir := filepath.Join(root, "opt")
		deployDir := filepath.Join(installDir, "deploy")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(installDir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(deployDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(deployDir, "install.sh"), scriptSrc, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(deployDir, "cashflux-server.env.example"), serverExample, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(deployDir, "caddy.env.example"), caddyExample, 0o644); err != nil {
			t.Fatal(err)
		}
		if existingServerEnv != "" {
			if err := os.WriteFile(filepath.Join(deployDir, "cashflux-server.env"), []byte(existingServerEnv), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for name, body := range map[string]string{
			"id":     "#!/bin/sh\necho 0\n",
			"git":    "#!/bin/sh\nexit 0\n",
			"docker": "#!/bin/sh\nif [ \"$3\" = \"run\" ]; then echo 'CASHFLUX_SERVER_TOKEN=tok-test'; echo 'CASHFLUX_SERVER_TOKEN_SHA256=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef'; fi\nexit 0\n",
		} {
			if err := os.WriteFile(filepath.Join(binDir, name), []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("sh", filepath.Join(deployDir, "install.sh"))
		cmd.Env = []string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"CASHFLUX_INSTALL_DIR=" + installDir,
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("install.sh failed: %v\n%s", err, out)
		}
		caddyBytes, err := os.ReadFile(filepath.Join(deployDir, "caddy.env"))
		if err != nil {
			t.Fatalf("read generated deploy/caddy.env: %v", err)
		}
		return string(caddyBytes), deployDir
	}

	t.Run("fresh install", func(t *testing.T) {
		got, _ := runInstall(t, "")
		if !strings.Contains(got, "CASHFLUX_DOMAIN=cashflux.example.com") || !strings.Contains(got, "CASHFLUX_TLS_EMAIL=admin@example.com") {
			t.Fatalf("unexpected fresh caddy.env:\n%s", got)
		}
		if strings.Contains(got, "CASHFLUX_SERVER_") {
			t.Fatalf("caddy.env must not contain server variables:\n%s", got)
		}
	})

	t.Run("existing server env migration", func(t *testing.T) {
		existing := strings.Join([]string{
			"CASHFLUX_DOMAIN=budget.example.test",
			"CASHFLUX_TLS_EMAIL=ops@example.test",
			"CASHFLUX_SERVER_MASTER_KEY=secret-master-key-value",
			"CASHFLUX_SERVER_SESSION_KEY=secret-session-key-value",
		}, "\n") + "\n"
		got, deployDir := runInstall(t, existing)
		if !strings.Contains(got, "CASHFLUX_DOMAIN=budget.example.test") || !strings.Contains(got, "CASHFLUX_TLS_EMAIL=ops@example.test") {
			t.Fatalf("expected migrated domain and email in caddy.env, got:\n%s", got)
		}
		if strings.Contains(got, "CASHFLUX_SERVER_") || strings.Contains(got, "secret-master-key") || strings.Contains(got, "secret-session-key") {
			t.Fatalf("caddy.env must not carry server secrets:\n%s", got)
		}
		serverAfter, err := os.ReadFile(filepath.Join(deployDir, "cashflux-server.env"))
		if err != nil {
			t.Fatalf("read existing deploy/cashflux-server.env after install: %v", err)
		}
		if string(serverAfter) != existing {
			t.Fatalf("install.sh modified existing deploy/cashflux-server.env:\ngot:\n%s\nwant:\n%s", serverAfter, existing)
		}
		if info, err := os.Stat(filepath.Join(deployDir, "cashflux-server.env")); err != nil {
			t.Fatalf("stat deploy/cashflux-server.env: %v", err)
		} else if info.Mode().Perm() != 0o600 {
			t.Fatalf("deploy/cashflux-server.env mode = %04o, want 0600", info.Mode().Perm())
		}
		if _, err := os.Stat(filepath.Join(deployDir, "cashflux-initial-token.txt")); !os.IsNotExist(err) {
			t.Fatalf("install.sh should not create deploy/cashflux-initial-token.txt on an existing install, stat err = %v", err)
		}
	})
}
