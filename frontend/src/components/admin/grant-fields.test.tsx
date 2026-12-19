import { describe, expect, it } from "vitest";
import { emptyGrant, grantBody, grantComplete } from "./grant-fields";

describe("Business selection for new grants and invites", () => {
  const v = { ...emptyGrant, roleId: "r", target: "branch:b" };
  it("does not treat no choice as All", () => {
    expect(grantComplete(v)).toBe(false);
    expect(() => grantBody(v)).toThrow();
    expect(grantComplete({...v, allTypes:true, types:["t"]})).toBe(false);
  });
  it("distinguishes explicit All and selected types", () => {
    expect(grantBody({...v, allTypes:true})).toMatchObject({allTypes:true, types:[]});
    expect(grantBody({...v, types:["t"]})).toMatchObject({allTypes:false, types:["t"], targetId:"b"});
    expect(grantBody({...v, target:"group:g"})).not.toHaveProperty("types");
  });
});
