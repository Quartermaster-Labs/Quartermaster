import { describe, expect, it } from "vitest";
import { clearFields, isOwn, LLAMA, onlyCtx, OTHER, ownParams, paramTip, SD, STRATA, variantFacts, type Param } from "./params";
import type { ModelVariant } from "../stores/api";

const v = (o: Partial<ModelVariant> = {}): ModelVariant => ({ name: "x", ctx: 0, vramTargetGB: 0, kvK: "", kvV: "", ...o }) as ModelVariant;

describe("what a variant sets itself", () => {
  it("takes 0 and off for a value only where they are one", () => {
    expect(isOwn(v({ ctxCheckpoints: 0 }), ["ctxCheckpoints"])).toBe(true);
    expect(isOwn(v({ dry: false }), ["dry"])).toBe(true);
    expect(isOwn(v({ ctxCheckpoints: null, dry: null }), ["ctxCheckpoints", "dry"])).toBe(false);
    expect(isOwn(v({ ctx: 0, mlock: false, ub: 0 }), ["ctx", "mlock", "ub"])).toBe(false);
  });
  it("clears a setting back to not set, whatever its type", () => {
    const x = v({ ctx: 8192, kvK: "q8_0", mlock: true, ctxCheckpoints: 0, temp: 0 });
    const keys = ["ctx", "kvK", "mlock", "ctxCheckpoints", "temp"] as const;
    clearFields(x, keys);
    expect(keys.map((k) => x[k])).toEqual([0, "", false, null, null]);
    expect(isOwn(x, keys)).toBe(false);
  });
  it("counts a setting with two halves, or two names, once", () => {
    expect(ownParams(v({ kvK: "q8_0", kvV: "q8_0" }), LLAMA)).toEqual(["kv"]);
    expect(ownParams(v({ cpuOffload: 4 }), LLAMA)).toHaveLength(1);
  });
});

describe("onlyCtx", () => {
  it("is false as soon as anything else would be lost", () => {
    expect(onlyCtx(v({ ctx: 32768, unlisted: false, kvK: "", ub: 0, temp: null }))).toBe(true);
    for (const own of [{ listenPort: 1251 }, { concurrencyLimit: 2 }, { setParams: "top_k: 5" }, { cacheRamMB: 2048 }, { temp: 0 }, { slotCache: false }]) {
      expect(onlyCtx(v({ ctx: 32768, ...own }))).toBe(false);
    }
  });
});

describe("variantFacts", () => {
  it("says what differs, most telling first", () => {
    expect(variantFacts(v({ ub: 512, kvK: "q8_0", kvV: "q8_0", ctx: 16384, parallel: 2 }))).toEqual(["16k ctx", "q8_0 KV", "2 slots", "ubatch 512"]);
    expect(variantFacts(v({ kvK: "f16", kvV: "q8_0", ctx: 1048576 }))).toEqual(["1M ctx", "f16/q8_0 KV"]);
    expect(variantFacts(v())).toEqual([]);
  });
});

describe("the tables", () => {
  const all = [LLAMA, STRATA, SD, OTHER].flatMap((t) => Object.values(t) as Param[]);
  it("explains every setting", () => {
    for (const q of all) {
      expect(q.help.length, q.name).toBeGreaterThan(20);
      expect(q.help, q.name).not.toMatch(/[\u2014\u2013]/);
      expect(q.unset ?? "", q.name).not.toMatch(/\.$/);
    }
  });
  it("puts what an unset one does under the text", () => {
    expect(paramTip(LLAMA.cram)).toMatchObject({ title: "Cache RAM (MiB)", flag: "-cram, --cache-ram", foot: "Unset: 8192." });
    expect(paramTip(LLAMA.cram, "same as Default").foot).toBe("Unset: same as Default.");
  });
});
