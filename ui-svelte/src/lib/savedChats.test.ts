import { describe, expect, it } from "vitest";
import { fullness, happened, size } from "./savedChats";

describe("happened", () => {
  it("calls a read-back file a success only once it was used", () => {
    expect(happened({ op: "restore-hit", outcome: "pending" }).tone).toBe("wait");
    expect(happened({ op: "restore-hit", outcome: "no-reuse" }).tone).toBe("bad");
    expect(happened({ op: "restore-hit", outcome: "reused" }).tone).toBe("good");
    expect(happened({ op: "restore-hit" }).tone).toBe("plain");
  });
  // The ops slotcache.go records.
  it("has words for every op the server sends", () => {
    for (const op of ["save", "save-skip", "restore-hit", "restore-seed", "miss", "error", "confirm-miss", "preamble-hit", "preamble-mint", "preamble-warm", "recurrent-skip-seed", "recurrent-skip-shorter"])
      expect(happened({ op }).text).not.toBe(op);
  });
  it("shows an op it does not know as it is", () => {
    expect(happened({ op: "new-thing" })).toEqual({ text: "new-thing", tone: "plain" });
  });
});

describe("fullness", () => {
  it("shows the space taken, and is full at either limit", () => {
    expect(fullness({ diskBytes: 6, maxBytes: 10, maxFiles: 10, files: Array(10) })).toEqual({ share: 0.6, full: true });
    expect(fullness({ diskBytes: 6, maxBytes: 10, maxFiles: 10, files: Array(2) })).toEqual({ share: 0.6, full: false });
  });
  it("is empty without limits or files", () => {
    expect(fullness({ files: null })).toEqual({ share: 0, full: false });
  });
});

describe("size", () => {
  it("keeps the unit and rounds to what matters", () => {
    expect(size(1602805296)).toBe("1.5 GB");
    expect(size(570225520)).toBe("544 MB");
    expect(size(undefined)).toBe("0 B");
  });
});
