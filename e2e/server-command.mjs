// How the suite starts cashflux-server. globalSetup builds it once into e2e/bin so
// specs that need a private server start it directly: `go run` relinks on every
// start, and killing it leaves the compiled child running on Linux.
import { execFileSync } from "node:child_process";
import { existsSync } from "node:fs";
import path from "node:path";

const here = import.meta.dirname;
const windows = process.platform === "win32";

export const SERVER_BINARY = path.join(here, "bin", windows ? "cashflux-server.exe" : "cashflux-server");

// serverCommand returns the [command, args] pair to spawn from the repo root. It
// falls back to `go run` when nothing has been built (an external or partial run).
export function serverCommand() {
  if (existsSync(SERVER_BINARY)) return [SERVER_BINARY, []];
  return [windows ? "go.exe" : "go", ["run", "./cmd/cashflux-server"]];
}

// stopServer ends a server started from serverCommand(). With the `go run`
// fallback the spawned process is the go tool, and killing it alone leaves the
// compiled server running as an orphan that holds its port and memory; so on
// macOS and Linux its children are signalled first.
export function stopServer(child, signal = "SIGTERM") {
  if (!child.pid || child.exitCode !== null || child.signalCode !== null) return;
  if (!windows) {
    try {
      execFileSync("pkill", [`-${signal.replace(/^SIG/, "")}`, "-P", String(child.pid)], { stdio: "ignore" });
    } catch {
      // pkill exits non-zero when there is no child, as with the built binary.
    }
  }
  child.kill(signal);
}
