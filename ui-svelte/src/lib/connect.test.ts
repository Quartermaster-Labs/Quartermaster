import { describe, expect, it } from "vitest";
import { maskKey, networkOf, pickCode, usableKeys } from "./connect";

describe("connect", () => {
  const keys = [
    { name: "Playground", key: "qm-p", models: [], builtin: true },
    { name: "all", key: "qm-a", models: [] },
    { name: "some", key: "qm-s", models: ["a"] },
  ];
  it("offers the keys that open the model at the address shown", () => {
    expect(usableKeys(keys, "a", false).map((k) => k.name)).toEqual(["all", "some"]);
    expect(usableKeys(keys, "b", false).map((k) => k.name)).toEqual(["all"]);
    expect(usableKeys(keys, "a", true).map((k) => k.name)).toEqual(["all"]);
  });
  it("tells the networks apart", () => {
    expect(["100.105.2.59", "192.168.2.250", "26.250.131.215", "203.0.113.5"].map((ip) => networkOf(`http://${ip}:1250/v1`))).toEqual(["Tailscale", "Your network", "VPN", "Public address"]);
  });
  it("never shows a whole key", () => {
    expect(maskKey("qm-0123456789abcdef")).toBe("qm-012••••••••");
  });
  it("starts with this system's commands, and with the first of anything else", () => {
    const shells = [{ name: "macOS, Linux", lang: "bash", code: "" }, { name: "Windows", lang: "powershell", code: "" }];
    expect(pickCode(shells, true)).toBe(1);
    expect(pickCode(shells, false)).toBe(0);
    expect(pickCode([{ name: "Version 1", lang: "json", code: "" }, { name: "Version 2", lang: "json", code: "" }], true)).toBe(0);
  });
});
