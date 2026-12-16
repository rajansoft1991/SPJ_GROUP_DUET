// Stops early, before npm installs or Next starts, when this Node cannot run SPJ_GROUP_DUET's web app.
// Uses no packages, so it works before node_modules exists. It never changes the installed Node.
import { readFileSync } from "node:fs";

const tested = readFileSync(new URL("../.nvmrc", import.meta.url), "utf8").trim();
const MIN = [22, 22, 2]; // jsdom and undici need 22.22.2 or later on the 22 line
const have = process.versions.node.split(".").map(Number);

const atLeast = (a, b) => a[0] !== b[0] ? a[0] > b[0] : a[1] !== b[1] ? a[1] > b[1] : a[2] >= b[2];
if (have[0] !== 22 || !atLeast(have, MIN)) {
  console.error(
    `Node ${process.versions.node} is not supported for the SPJ_GROUP_DUET web app.\n` +
      `Use Node ${tested} (the tested release; any Node 22 from ${MIN.join(".")} also works).\n` +
      `Install it from https://nodejs.org/en/download or with a version manager, then run the command again.\n` +
      `See docs/TOOLCHAIN.md.`,
  );
  process.exit(1);
}
