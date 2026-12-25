import { describe, expect, it } from "vitest";
import { roomOf } from "./room";

describe("roomOf", () => {
  it("adds a mark at every step down, so a narrower rule always comes on top", () => {
    expect(roomOf(80)).toBe("");
    expect(roomOf(52)).toBe("");
    expect(roomOf(51)).toBe("narrow");
    expect(roomOf(39)).toBe("narrow snug");
    expect(roomOf(20)).toBe("narrow snug tight");
  });
});
