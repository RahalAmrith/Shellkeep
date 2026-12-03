// Cross-platform bridge: builds ../../frontend (React/Vite) and copies its dist/ here so Go can embed it.
import { execSync } from "node:child_process";
import { existsSync, rmSync, cpSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const ui = join(here, "..", "..", "frontend");
const run = (cmd) => execSync(cmd, { cwd: ui, stdio: "inherit" });

if (!existsSync(join(ui, "node_modules"))) run("npm ci");
run("npm run build");
rmSync(join(here, "dist"), { recursive: true, force: true });
cpSync(join(ui, "dist"), join(here, "dist"), { recursive: true });
console.log("frontend embedded:", join(here, "dist"));
