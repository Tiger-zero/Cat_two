import { defineConfig } from "vite";
import appConfig from "../../vite.config.mjs";

// A background edit during the browser smoke test must not remount the application.
export default defineConfig({ ...appConfig, server: { ...appConfig.server, watch: null, hmr: false } });
