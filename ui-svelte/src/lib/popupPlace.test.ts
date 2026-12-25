import { describe, expect, it } from "vitest";
import { placeMenu, placePanel } from "./popupPlace";

const win = { width: 1000, height: 800 };
const button = (left: number, top: number) => ({ left, right: left + 32, top, bottom: top + 32 });

describe("placeMenu", () => {
  it("hangs under the button, right edges in line", () => {
    expect(placeMenu(button(900, 100), { width: 256, height: 200 }, win)).toMatchObject({ left: 676, top: 136 });
  });
  it("moves sideways rather than leave the window", () => {
    expect(placeMenu(button(100, 100), { width: 256, height: 200 }, win).left).toBe(8);
    expect(placeMenu(button(980, 100), { width: 256, height: 200 }, win).left).toBe(736);
  });
  it("opens upward only when it does not fit below and there is more room above", () => {
    expect(placeMenu(button(900, 700), { width: 256, height: 200 }, win).top).toBe(496);
    expect(placeMenu(button(900, 300), { width: 256, height: 600 }, win)).toMatchObject({ top: 336, maxHeight: 456 });
  });
});

describe("placePanel", () => {
  const want = { width: 480, height: 400 };
  it("keeps the edge it was asked to keep", () => {
    expect(placePanel(button(300, 100), want, win)).toMatchObject({ left: 300, up: false, offset: 136, maxHeight: 400 });
    expect(placePanel(button(900, 100), want, win, "right").left).toBe(452);
  });
  it("stays in the window, and is no wider than it", () => {
    expect(placePanel(button(900, 100), want, win).left).toBe(512);
    expect(placePanel(button(10, 100), want, { width: 360, height: 800 })).toMatchObject({ left: 8, width: 344 });
  });
  it("opens upward from the bottom of the window, measured from there", () => {
    expect(placePanel(button(300, 740), want, win)).toMatchObject({ up: true, offset: 64, maxHeight: 400 });
  });
});
