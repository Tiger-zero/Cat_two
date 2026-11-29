import { resolve } from "node:path";
import { defineConfig } from "@playwright/test";

const repository = resolve(__dirname, "../../..");
const backend = "http://127.0.0.1:18081";
const dataPathFile = resolve(repository, "web/node_modules/.cache/app-smoke-data-path");
const baseURL = "http://127.0.0.1:3075";

export default defineConfig({
  testDir: ".",
  testMatch: "app-smoke.spec.ts",
  workers: 1,
  reporter: "list",
  timeout: 150_000,
  outputDir: "../../node_modules/.cache/app-smoke-results",
  use: {
    baseURL,
    browserName: "chromium",
    launchOptions: { executablePath: process.env.CAT_TWO_CHROMIUM_EXECUTABLE },
    viewport: { width: 1280, height: 900 },
    actionTimeout: 10_000,
    trace: "off",
  },
  webServer: [
    {
      cwd: repository,
      command: `set -eu
umask 077
data=$(mktemp -d)
trap 'rm -rf -- "$data"; rm -f -- "$SMOKE_DATA_PATH_FILE"' EXIT
mkdir -p -- "$(dirname "$SMOKE_DATA_PATH_FILE")"
printf '%s' "$data" > "$SMOKE_DATA_PATH_FILE"
trap 'exit 143' TERM
go run -buildvcs=true ./cmd/memos --addr 127.0.0.1 --port 18081 --unix-sock= --instance-url= \
  --driver sqlite --data "$data" --dsn "$data/smoke.db" --config-apply=off`,
      env: { SMOKE_DATA_PATH_FILE: dataPathFile },
      url: `${backend}/healthz`,
      timeout: 180_000,
      reuseExistingServer: false,
      gracefulShutdown: { signal: "SIGTERM", timeout: 5_000 },
    },
    {
      cwd: resolve(repository, "web"),
      command: process.env.CAT_TWO_SMOKE_DIST
        ? 'pnpm exec vite preview --outDir "$CAT_TWO_SMOKE_DIST" --host 127.0.0.1 --port 3075 --strictPort'
        : "pnpm exec vite --config tests/browser/app-smoke-vite.config.mts --host 127.0.0.1 --port 3075 --strictPort",
      env: { DEV_PROXY_SERVER: backend },
      url: baseURL,
      timeout: 60_000,
      reuseExistingServer: false,
    },
  ],
});
