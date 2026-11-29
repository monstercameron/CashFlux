// Builds everything the browser suite serves (the three wasm apps, their Go
// runtime glue and the sync server) so CI can compile once and hand the result to
// every shard, which then runs with E2E_SKIP_BUILD=1.
import globalSetup from "./global-setup.mjs";

delete process.env.E2E_SKIP_BUILD;
globalSetup();
