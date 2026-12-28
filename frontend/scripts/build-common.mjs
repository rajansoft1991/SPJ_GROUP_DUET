// Duet D3 (demo): the Common-only frontend build: no plug-in business module's pages, code or menu
// entries (next.config.ts, SPJ_MODULES). Works the same on Windows, macOS and Linux.
import { spawnSync } from "node:child_process";

const r = spawnSync("npx", ["next", "build"], { stdio: "inherit", shell: true, env: { ...process.env, SPJ_MODULES: "" } });
process.exit(r.status ?? 1);
