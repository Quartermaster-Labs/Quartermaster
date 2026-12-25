import { describe, expect, it } from "vitest";
import { placeMenu } from "./popupPlace";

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
