import { describe, expect, it } from "vitest";
import { viewPath } from "./machineView";
import { machineState, isTailscale, linkParts } from "./machines";
import type { Machine } from "./machines";

describe("viewPath", () => {
  it("sends the dashboard's requests to the machine shown", () => {
    expect(viewPath("/api/events", "ab12")).toBe("/api/machines/ab12/view/api/events");
    expect(viewPath("/upstream/a%2Fb/?_=1", "ab12")).toBe("/api/machines/ab12/view/upstream/a%2Fb/?_=1");
    expect(viewPath("/api/models/x/override", "ab12")).toBe("/api/machines/ab12/view/api/models/x/override");
  });
  it("keeps what belongs to this one", () => {
    for (const p of ["/api/machines", "/api/machines/x/view/running", "/api/mode", "/api/app/quit", "/ui/", "https://example.com/api/x", "//example.com/x"]) expect(viewPath(p, "ab12")).toBe(p);
  });
});

const base: Machine = {
  id: "a", name: "Desktop", slug: "desktop", addresses: [], access: "full", granted: "full",
  online: true, reachable: true, auto: true, pairedAt: "2026-01-01T00:00:00Z",
};

describe("machineState", () => {
  it("says what stands in the way, worst first", () => {
    expect(machineState(base, 0)).toMatchObject({ tone: "on", view: true, use: true });
    expect(machineState({ ...base, granted: "models" }, 0)).toMatchObject({ tone: "on", view: false, use: true });
    expect(machineState({ ...base, granted: "none" }, 0)).toMatchObject({ view: false, use: false });
    expect(machineState({ ...base, reachable: false }, 0)).toMatchObject({ tone: "warn", view: false, use: false });
    expect(machineState({ ...base, online: false, reachable: false }, 0)).toMatchObject({ tone: "off", text: "Offline" });
    expect(machineState({ ...base, removed: true }, 0).text).toContain("removed");
  });
  it("does not blame a firewall for a machine that shares nothing", () => {
    expect(machineState({ ...base, granted: "none", reachable: false }, 0).text).toContain("no access");
  });
  it("says how long it has been gone", () => {
    expect(machineState({ ...base, online: false, reachable: false, lastSeen: 1000 }, 1000 + 3 * 3600_000).text).toBe("Offline, last seen 3 hours ago");
  });
});

describe("addresses", () => {
  it("knows Tailscale's range", () => {
    expect(isTailscale("100.64.0.2:1252")).toBe(true);
    expect(isTailscale("100.127.1.1")).toBe(true);
    expect(isTailscale("100.128.1.1")).toBe(false);
    expect(isTailscale("192.168.1.2:1252")).toBe(false);
  });
  it("takes a link apart", () => {
    expect(linkParts("qm://ABCD-EFGH-JKLM@100.64.0.2:1252,192.168.1.2:1252")).toEqual({ code: "ABCD-EFGH-JKLM", addresses: ["100.64.0.2:1252", "192.168.1.2:1252"] });
    expect(linkParts("ABCD-EFGH-JKLM")).toEqual({ code: "ABCD-EFGH-JKLM", addresses: [] });
  });
});
