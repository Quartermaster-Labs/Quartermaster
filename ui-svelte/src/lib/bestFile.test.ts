import { describe, expect, it } from "vitest";
import type { FileOption, HubEstimate } from "./hubApi";
import { bestFile, isHelper, repoTitle, shortFile } from "./bestFile";

const f = (group: string, gb: number, over: Partial<FileOption> = {}): FileOption => ({ group, label: group, files: [], sizeBytes: gb * 2 ** 30, projector: false, aux: false, local: false, stale: false, ...over });
const e = (over: Partial<HubEstimate>): HubEstimate => ({ repo: "", path: "", fits: true, ctx: 100_000, maxCtx: 262_144, atMax: false, offload: false, estVramGB: 1, targetVramGB: 22, ...over });

describe("bestFile", () => {
  it("takes the largest that fits the card, by size alone at first", () => {
    expect(bestFile([f("a", 8), f("b", 16), f("c", 30), f("proj", 1, { projector: true })], {}, 22)?.file.group).toBe("b");
  });
  it("lets the real sizing overrule the size", () => {
    const files = [f("a", 8), f("b", 16), f("c", 18)];
    expect(bestFile(files, { b: e({ ctx: 4096 }), c: e({ offload: true }) }, 22)?.file.group).toBe("a");
  });
  it("never offers a helper as the model", () => {
    expect(bestFile([f("mtp-Qwen4-35B-A3B-BF16.gguf", 3.5), f("imatrix_unsloth.gguf", 0.1), f("Qwen4-35B-DFlash2-Q8_0.gguf", 1), f("Qwen4-35B-UD-IQ1_S.gguf", 19.8)], {}, 22)?.file.group).toBe("Qwen4-35B-UD-IQ1_S.gguf");
    expect(isHelper({ label: "Qwen3.8-Flash-Next-Q4_K_M.gguf" })).toBe(false);
    expect(isHelper({ label: "Qwen4-MTP-IQ3.gguf" })).toBe(false); // a whole model with the guesser built in
  });
  it("lets a mixture-of-experts model go further over the card than a dense one", () => {
    const files = [f("iq1", 19.8), f("iq2", 23), f("iq4", 29.8), f("q5", 38)];
    const est = Object.fromEntries(files.map((x) => [x.group, e({ offload: true })]));
    expect(bestFile(files, est, 21.8, "Qwen4-35B-A3B-GGUF")).toMatchObject({ file: { group: "iq4" }, whole: false });
    expect(bestFile(files, est, 21.8, "Some-70B-GGUF")?.file.group).toBe("iq2");
  });
  it("falls back to the smallest that runs, or to nothing", () => {
    expect(bestFile([f("a", 30), f("b", 40)], {}, 22)?.file.group).toBe("a");
    expect(bestFile([f("a", 300)], {}, 22)).toBeUndefined();
    expect(bestFile([f("readme", 0.1, { aux: true })], {}, 22)).toBeUndefined();
  });
});

it("shortens file names to what tells them apart", () => {
  expect(shortFile("Qwen4-35B-A3B-UD-IQ4_XS-00001-of-00002.gguf", "Qwen4-35B-A3B-GGUF")).toBe("UD-IQ4_XS");
  expect(shortFile("mmproj-F16.gguf", "Qwen4-35B-A3B-GGUF")).toBe("mmproj-F16");
  expect(shortFile("Model.gguf", "Model-GGUF")).toBe("Model");
  expect(repoTitle("Qwen4-35B-A3B-GGUF")).toBe("Qwen4 35B A3B");
});
