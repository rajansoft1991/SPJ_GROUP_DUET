import { describe, expect, it } from "vitest";

import { builtModules, moduleBuilt } from "./modules-build";

describe("plug-in modules in a frontend build", () => {
  it("a Common-only build carries no plug-in module, and Common modules are always built", () => {
    expect(builtModules("")).toEqual([]);
    expect(moduleBuilt("pump", [])).toBe(false);
    expect(moduleBuilt("yard", [])).toBe(false);
    expect(moduleBuilt("sales", [])).toBe(true);
    expect(moduleBuilt("finance", [])).toBe(true);
  });
  it("a build with the Fuel station carries it and nothing else", () => {
    expect(builtModules("pump")).toEqual(["pump"]);
    expect(moduleBuilt("pump", ["pump"])).toBe(true);
    expect(moduleBuilt("yard", ["pump"])).toBe(false);
  });
});
