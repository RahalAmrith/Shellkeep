// Stamp the release version into app/build/config.yml (the single source for plist/NSIS/nfpm/exe metadata).
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
const [, , file, version] = process.argv;
if (!file || !/^\d+\.\d+\.\d+([-.+][0-9A-Za-z.-]+)?$/.test(version ?? "")) { console.error("usage: set-version.mjs <config.yml> <semver>"); process.exit(2); }
let n = 0;
const out = readFileSync(file, "utf8").replace(/^(\s{2}version:\s*)"[^"]*"/m, (_, p) => { n++; return `${p}"${version}"`; });
if (n !== 1) { console.error("could not find the info.version line in", file); process.exit(1); }
writeFileSync(file, out);
// The app reads its own version from app/version.txt (embedded), used by the update check.
writeFileSync(join(dirname(file), "..", "version.txt"), version + "\n");
console.log("version set to", version);
