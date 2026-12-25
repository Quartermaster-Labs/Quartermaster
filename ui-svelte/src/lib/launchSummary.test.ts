import { describe, it, expect } from "vitest";
import { backendName, launchSummary, specText } from "./launchSummary";
import type { Model } from "./types";
import type { ModelConfig } from "../stores/api";

const model = { id: "m", ctx: 65536 } as Model;
const cmd = String.raw`"E:\bin\llama\b1\llama-server.exe" -m x.gguf -c 131072 -ngl 99 -ctk q8_0 -ctv q8_0 --parallel 2 --spec-type draft-mtp,ngram-mod`;
const cfg = {
  blockCount: 65,
  backends: [
    { id: "a", kind: "llama", name: "llama.cpp", path: String.raw`E:\bin\llama\b1\llama-server.exe`, default: true, version: "b1" },
    { id: "b", kind: "llama", name: "other", path: String.raw`E:\bin\other.exe`, default: false },
  ],
} as unknown as ModelConfig;

describe("launchSummary", () => {
  it("reads a chat model's command, per conversation", () => {
    expect(launchSummary(model, cmd, cfg)).toEqual([
      ["Context", "64k"], ["Layers", "65 of 65"], ["Conversation cache", "q8_0"],
      ["Speed-up", "Draft layers + repeats"], ["Answers at once", "2"], ["Backend", "llama.cpp b1"],
    ]);
  });
  it("reads a picture model's command", () => {
    const s = launchSummary({ id: "z" } as Model, "/opt/sd-server --steps 8 --cfg-scale 1 --width 1024 --height 768");
    expect(s).toEqual([["Steps", "8"], ["Guidance", "1"], ["Size", "1024 x 768"], ["Weights", "On the graphics card"], ["Backend", "sd-server"]]);
  });
});

it("names", () => {
  expect(specText("none")).toBe("Off");
  expect(specText("ngram-mod")).toBe("Repeats");
  expect(backendName("/opt/llama-server -m x")).toBe("llama-server");
});
