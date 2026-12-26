import { describe, expect, it } from "vitest";
import type { ModelVariant } from "../stores/api";
import { copyVariant } from "./variantCopy";

const v = (o: object) => o as ModelVariant;

describe("copyVariant", () => {
  it("copies every setting under a new name", () => {
    const from = v({ name: "2-slot", ctx: 65536, parallel: 2, temp: 0, dry: null });
    expect(copyVariant(from, ["2-slot"])).toEqual({ ...from, name: "2-slot-copy" });
  });
  it("finds a free name, whatever the case", () => {
    expect(copyVariant(v({ name: "a" }), ["a", "A-Copy", "a-copy2"]).name).toBe("a-copy3");
    expect(copyVariant(v({ name: "" }), []).name).toBe("variant-copy");
  });
  it("keeps the projector of the vision variant on the GPU", () => {
    expect(copyVariant(v({ name: "vision" }), []).mmproj).toBe("gpu");
    expect(copyVariant(v({ name: "vision", mmproj: "ram" }), []).mmproj).toBe("ram");
    expect(copyVariant(v({ name: "game" }), []).mmproj).toBeUndefined();
  });
});
