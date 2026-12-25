import { describe, expect, it } from "vitest";
import { ago, capital, span } from "./when";

describe("span", () => {
  it("never rounds up into the next unit's zero", () => {
    expect(span(9_400)).toBe("9.4 s");
    expect(span(9_960)).toBe("10 s");
    expect(span(59_600)).toBe("59 s");
    expect(span(119_900)).toBe("1 min 59 s");
    expect(span(5_400_000)).toBe("1.5 h");
  });
});

describe("ago", () => {
  it("steps through the units and never goes negative", () => {
    expect(ago(1000, 0)).toBe("just now");
    expect(ago(0, 18_000)).toBe("18 s ago");
    expect(ago(0, 125_000)).toBe("2 min ago");
    expect(ago(0, 7_300_000)).toBe("2 h ago");
    expect(capital(ago(0, 0))).toBe("Just now");
  });
});
