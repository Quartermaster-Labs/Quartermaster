import { describe, expect, it } from "vitest";
import { previewMismatch } from "./previewCheck";

describe("previewMismatch", () => {
  it("agrees when window and drafter match", () => {
    expect(previewMismatch({ ctx: 217088, spec: "draft-dflash" }, { ctx: 217088, spec: "draft-dflash" })).toBeNull();
  });

  it("flags the vision-variant bug: no drafter previewed, DFlash launched", () => {
    const m = previewMismatch({ ctx: 946176, spec: "ngram-mod" }, { ctx: 217088, spec: "draft-dflash" });
    expect(m).toMatch(/no drafter/);
    expect(m).toMatch(/draft-dflash/);
  });

  it("flags a drafter previewed that the launch does not run", () => {
    expect(previewMismatch({ ctx: 100000, spec: "draft-mtp" }, { ctx: 100000 })).toMatch(/no drafter/);
  });

  it("ignores lookup stages and stage order", () => {
    expect(
      previewMismatch({ ctx: 65536, spec: "ngram-mod+draft-mtp" }, { ctx: 65536, spec: "draft-mtp" }),
    ).toBeNull();
  });

  it("flags a window far from the saved -c", () => {
    expect(previewMismatch({ ctx: 924000, spec: "" }, { ctx: 217088, spec: "" })).toMatch(/-c 217088/);
  });

  it("tolerates live-VRAM noise in the window", () => {
    // 5% and under the absolute slack: both are noise.
    expect(previewMismatch({ ctx: 225280, spec: "" }, { ctx: 217088, spec: "" })).toBeNull();
    expect(previewMismatch({ ctx: 20000, spec: "" }, { ctx: 16384, spec: "" })).toBeNull();
  });

  it("stays quiet with nothing to compare or a held-back plan", () => {
    expect(previewMismatch({ ctx: 1, spec: "" }, undefined)).toBeNull();
    expect(previewMismatch({ ctx: 1, spec: "", heldBackGB: 2 }, { ctx: 200000, spec: "draft-dflash" })).toBeNull();
  });
});
