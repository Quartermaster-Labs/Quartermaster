import { describe, it, expect } from "vitest";
import { modelTitle, nameParts, niceName, tokensK, variantLabel } from "./modelName";

const m = (id: string, quant = "", name = "") => ({ id, quant, name });

describe("nameParts", () => {
  it("separates the name, the weight type and the variant", () => {
    expect(nameParts(m("qwen3.8-27b-ud3-iq4_xs-32k", "IQ4_XS"))).toEqual({ title: "Qwen3.8 27B UD3", quant: "IQ4_XS", variant: "32k" });
    expect(nameParts(m("gemma-4-12b-it-qat-ud-q4_k_xl", "UD-Q4_K_XL"))).toEqual({ title: "Gemma 4 12B IT QAT", quant: "UD-Q4_K_XL", variant: "" });
  });
  it("keeps a name the user typed", () => {
    expect(modelTitle(m("qwen3.8-27b-iq4_xs-32k", "IQ4_XS", "My model"))).toBe("My model");
  });
  it("copes with an id that names no weight type", () => {
    expect(nameParts(m("some-model")).title).toBe("Some Model");
  });
});

it("modelTitle names the variant", () => {
  expect(modelTitle(m("qwen3.8-27b-iq4_xs-32k", "IQ4_XS"))).toBe("Qwen3.8 27B, 32k context");
});

it("small labels", () => {
  expect(niceName("qwen4-35b-a3b")).toBe("Qwen4 35B A3B");
  expect(variantLabel("")).toBe("Default");
  expect(variantLabel("vision")).toBe("Vision");
  expect([tokensK(262144), tokensK(32768), tokensK(1048576), tokensK(812)]).toEqual(["256k", "32k", "1M", "812"]);
});
