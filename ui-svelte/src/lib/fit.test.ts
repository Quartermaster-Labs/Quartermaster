import { describe, expect, it } from "vitest";
import { fitText } from "./fit";

const card = { totalGB: [24], freeGB: [20] };
describe("fitText", () => {
  it("says nothing without a size or a card", () => {
    expect(fitText({ needGB: 0, ...card, running: [] })).toBe("");
    expect(fitText({ needGB: 5, totalGB: [], freeGB: [], running: [] })).toBe("");
  });
  it("fits, alone and beside others", () => {
    expect(fitText({ needGB: 14.4, ...card, running: [] })).toBe("Takes 14.4 GB. It fits.");
    expect(fitText({ needGB: 5, ...card, running: ["A", "B"] })).toBe("Takes 5.0 GB. It fits beside A and B.");
  });
  it("adds up several cards", () => {
    expect(fitText({ needGB: 30, totalGB: [24, 16], freeGB: [20, 14], running: [] })).toContain("It fits.");
  });
  it("names what is in the way", () => {
    expect(fitText({ needGB: 22, totalGB: [24], freeGB: [4], running: ["A"] })).toContain("no room for it beside A");
    expect(fitText({ needGB: 22, ...card, running: [] })).toContain("Other programs");
    expect(fitText({ needGB: 40, ...card, running: ["A"] })).toContain("more than the card holds");
  });
});
