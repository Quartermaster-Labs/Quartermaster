import { describe, it, expect } from "vitest";
import { formatDuration, shortReqPath } from "./activityFormat";

describe("formatDuration", () => {
  it("converts ms to seconds with two decimals", () => {
    expect(formatDuration(9231)).toBe("9.23s");
  });
});

describe("shortReqPath", () => {
  it("drops the version prefix", () => {
    expect(shortReqPath("/v1/chat/completions")).toBe("chat/completions");
    expect(shortReqPath("/upstream/foo")).toBe("upstream/foo");
  });
});
