/** CODE-LOCK-01: the code rules shown at the field match the server's (internal/codes). */
import { describe, expect, it } from "vitest";
import { CODE_FOUR, CODE_GROUP, CODE_NODE, checkCode, codeHint } from "./codes";

describe("checkCode", () => {
  it.each(["company", "branch"] as const)(
    "%s: exactly 4 letters or digits",
    (level) => {
      for (const ok of ["ABCD", "0001", "1234", " ab12 "])
        expect(checkCode(level, ok)).toEqual({
          code: ok.trim().toUpperCase(),
          message: "",
        });
      for (const bad of [
        "ABC",
        "ABCDE",
        "",
        "   ",
        "AB 12",
        "AB-1",
        "AB_1",
        "ÄBCD",
        "AB\t12",
      ])
        expect(checkCode(level, bad)).toEqual({ code: "", message: CODE_FOUR });
    },
  );
  it("group: 4 characters starting with a letter", () => {
    expect(checkCode("group", "grp1").code).toBe("GRP1");
    expect(checkCode("group", "G_01").code).toBe("G_01");
    for (const bad of ["GRP", "GRP12", "1GRP", "_GRP", "GR-1"])
      expect(checkCode("group", bad).message).toBe(CODE_GROUP);
  });
  it.each(["category", "subCategory", "type"] as const)(
    "%s: 5 to 30, starting with a letter",
    (level) => {
      expect(checkCode(level, "trade").code).toBe("TRADE");
      expect(checkCode(level, "fixed_pump").code).toBe("FIXED_PUMP");
      expect(checkCode(level, "A".repeat(30)).code).toBe("A".repeat(30));
      for (const bad of [
        "TRAD",
        "A".repeat(31),
        "1TRADE",
        "_TRADE",
        "FIXED PUMP",
        "FIXED-PUMP",
      ])
        expect(checkCode(level, bad).message).toBe(CODE_NODE);
    },
  );
  it("never cuts or pads a pasted value", () => {
    expect(checkCode("branch", "ABCDEFGH")).toEqual({
      code: "",
      message: CODE_FOUR,
    });
    expect(checkCode("branch", "AB")).toEqual({ code: "", message: CODE_FOUR });
  });
  it("hints", () => {
    expect(codeHint("branch")).toBe(CODE_FOUR);
    expect(codeHint("group")).toBe(CODE_GROUP);
    expect(codeHint("type")).toBe(CODE_NODE);
  });
});
