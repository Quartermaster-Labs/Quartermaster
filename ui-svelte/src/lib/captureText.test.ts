import { describe, expect, it } from "vitest";
import type { ReqRespCapture } from "./types";
import { answered, asked } from "./captureText";

const cap = (req: unknown, resp: unknown): ReqRespCapture => {
  const enc = (v: unknown) => btoa(String.fromCharCode(...new TextEncoder().encode(typeof v === "string" ? v : JSON.stringify(v))));
  return { id: 1, req_path: "", req_headers: {}, resp_headers: {}, req_body: enc(req), resp_body: enc(resp) };
};

describe("asked", () => {
  it("takes the last thing a person said, also from parts", () => {
    expect(asked(cap({ messages: [{ role: "user", content: "one" }, { role: "assistant", content: "x" }, { role: "user", content: [{ type: "image_url" }, { type: "text", text: "două" }] }, { role: "tool", content: "t" }] }, ""))).toBe("două");
  });
  it("reads prompts and speech input, and shrugs at the rest", () => {
    expect(asked(cap({ prompt: "a cat" }, ""))).toBe("a cat");
    expect(asked(cap({ input: "read this" }, ""))).toBe("read this");
    expect(asked(cap("--multipart", ""))).toBe("");
  });
});

describe("answered", () => {
  it("joins a stream, reads a whole answer, and an error", () => {
    expect(answered(cap("", 'data: {"choices":[{"delta":{"content":"He"}}]}\n\ndata: {"choices":[{"delta":{"content":"y"}}]}\n\ndata: [DONE]\n'))).toBe("Hey");
    expect(answered(cap("", { choices: [{ message: { content: "ok" } }] }))).toBe("ok");
    expect(answered(cap("", { error: { message: "no room" } }))).toBe("no room");
  });
});
