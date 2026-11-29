// How the suite starts cashflux-server. globalSetup builds it once into e2e/bin so
// specs that need a private server start it directly: `go run` relinks on every
// start, and killing it leaves the compiled child running on Linux.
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
