import { describe, it, expect } from "vitest";
import { forModel, type ChatMessage } from "./types";
import { dateChangeNote, dateLineFor, localDay } from "../components/playground/chatHelpers";

const img = { type: "image_url", image_url: { url: "data:image/png;base64,AA" } } as const;

describe("forModel", () => {
  it("returns a plain message untouched", () => {
    const m: ChatMessage = { role: "user", content: "hi" };
    expect(forModel(m)).toBe(m);
  });

  it("puts a date note in front of string content and drops the field", () => {
    const out = forModel({ role: "user", content: "hi", dateNote: "Context - the date is now X." });
    expect(out.content).toBe("Context - the date is now X.\n\nhi");
    expect("dateNote" in out).toBe(false);
  });

  it("puts a date note as the first part of multipart content", () => {
    const out = forModel({ role: "user", content: [{ type: "text", text: "look" }, img], dateNote: "N" });
    expect(out.content).toEqual([{ type: "text", text: "N" }, { type: "text", text: "look" }, img]);
  });

  it("puts a date note in front of a digest, keeping media after it", () => {
    const out = forModel({
      role: "user",
      content: [{ type: "text", text: "long original" }, img],
      digest: "D",
      digestInfo: { parts: 2, tokens: 10 },
      dateNote: "N",
    });
    expect(out.content).toEqual([{ type: "text", text: "N" }, { type: "text", text: "D" }, img]);
    expect("digest" in out || "digestInfo" in out).toBe(false);
  });
});

describe("date line helpers", () => {
  it("keys the day on the local calendar date", () => {
    expect(localDay(new Date(2026, 0, 5, 23, 59))).toBe("2026-01-05");
    expect(localDay(new Date(2026, 0, 6, 0, 1))).toBe("2026-01-06");
  });

  it("renders the frozen line and the change note as labelled context", () => {
    const d = new Date(2026, 10, 29, 12);
    expect(dateLineFor(d)).toMatch(/^Context - date when this conversation started /);
    expect(dateChangeNote(d)).toMatch(/^Context - the date is now /);
    expect(dateLineFor(d)).toBe(dateLineFor(new Date(2026, 10, 29, 20)));
  });
});
