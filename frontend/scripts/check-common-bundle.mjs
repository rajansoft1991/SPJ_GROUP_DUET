// Duet D3 (demo): after `npm run build:common`, proves the build carries no plug-in business module:
// no Fuel station, Sample yard or Warehouse (CNF) route, and none of their screens' text in the browser bundle or the
// server code. Source maps are skipped (a map of menu.ts quotes its own import line). Exits 1 on a find.
import { readdirSync, readFileSync, statSync, existsSync } from "node:fs";
import { join } from "node:path";

const root = ".next";
const markers = ["Pump days and shifts", "Fuel On Call", "pump/days", "pump/orders", "Tank dips", "Petroleum masters", "Shift and day closing", "Sample yard", "yard/notes", "Warehouse masters", "cnf/gate-passes", "Lifting certificates", "Book vs physical"];
const found = [];
const walk = (dir) => {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (name === "cache") continue;
    const st = statSync(p);
    if (st.isDirectory()) {
      if (/[\\/]app[\\/]c[\\/]\[companyId\][\\/](pump|yard|cnf)$/.test(p)) found.push(`route ${p}`);
      walk(p);
    } else if (!p.endsWith(".map") && st.size < 20_000_000) {
      const text = readFileSync(p, "utf8");
      for (const m of markers) if (text.includes(m)) found.push(`${m} in ${p}`);
    }
  }
};
if (!existsSync(root)) {
  console.error("No build found: run npm run build:common first.");
  process.exit(1);
}
walk(root);
if (found.length) {
  console.error("The Common-only build carries module code:\n" + found.slice(0, 20).join("\n"));
  process.exit(1);
}
console.log("Common-only build: no Fuel station, Sample yard or Warehouse (CNF) route, screen or menu entry.");
