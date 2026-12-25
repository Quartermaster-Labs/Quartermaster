import { describe, expect, it } from "vitest";
import { aboutLeft, directCall, lastPicture, pickModel, pictureModels, pictureSetup, SHAPES, voiceName } from "./makeTools";
import type { Model } from "./types";

const image = (id: string, more: Partial<Model> = {}) => ({ id, name: "", state: "stopped", capabilities: { image_generation: true }, ...more }) as unknown as Model;

describe("picture models", () => {
  it("leaves out models that only change a picture", () => {
    const all = [image("qwen-image-edit-2511-q4"), image("flux1-kontext-dev-q8"), image("Qwen_Image_Edit-Q5"), image("flux1-fill-dev-q8"), image("z-image-turbo-q8_0")];
    expect(pictureModels(all).map((m) => m.id)).toEqual(["z-image-turbo-q8_0"]);
  });

  it("falls back to the first when the wanted one is gone", () => {
    const list = [image("a"), image("b")];
    expect(pickModel(list, "", "b")?.id).toBe("b");
    expect(pickModel(list, "gone")?.id).toBe("a");
    expect(pickModel([])).toBeUndefined();
  });

  it("offers every shape within the model's size limit", () => {
    const s = pictureSetup(image("z-image-turbo-q8_0"));
    expect(Object.keys(s.sizes)).toEqual(SHAPES.map((x) => x.id));
    for (const [w, h] of Object.values(s.sizes)) {
      expect(Math.max(w, h)).toBeLessThanOrEqual(s.maxDim);
      expect(w % 8).toBe(0);
      expect(h % 8).toBe(0);
    }
    expect(s.sizes.wide[0]).toBeGreaterThan(s.sizes.wide[1]);
    expect(s.sizes.tall[1]).toBeGreaterThan(s.sizes.tall[0]);
    expect("last" in s).toBe(false);
  });
});

describe("composer modes", () => {
  it("turns the message into the call the server runs", () => {
    expect(directCall({ kind: "picture", model: "m" }, "a cat")).toEqual({ tool: "create_picture", args: { prompt: "a cat", shape: "square", change_last: false } });
    expect(directCall({ kind: "picture", model: "m", shape: "tall", from: "/x.png" }, "add snow").args).toEqual({ prompt: "add snow", shape: "tall", change_last: true });
    expect(directCall({ kind: "speech", model: "m" }, "hello")).toEqual({ tool: "read_aloud", args: { text: "hello" } });
  });
});

describe("lastPicture", () => {
  const made = (url: string) => ({ content: "", searches: [{ kind: "picture", file: { url } as never }] });
  const sent = (url: string) => ({ content: [{ type: "image_url", image_url: { url } }] });

  it("takes the newest, made or attached", () => {
    expect(lastPicture([made("a"), sent("b")])).toBe("b");
    expect(lastPicture([sent("b"), made("a"), { content: "thanks" }])).toBe("a");
  });
  it("ignores a picture that failed and a recording", () => {
    expect(lastPicture([{ content: "", searches: [{ kind: "picture" }, { kind: "speech", file: { url: "s" } as never }] }])).toBeUndefined();
  });
});

describe("words", () => {
  it("names voices", () => {
    expect(voiceName("af_heart")).toBe("Heart");
    expect(voiceName("my-uncle")).toBe("My uncle");
    expect(voiceName("")).toBe("Default voice");
  });
  it("says roughly how long", () => {
    expect([0, 5, 21, 54, 58, 130].map(aboutLeft)).toEqual(["", "a few seconds left", "about 20 seconds left", "about 55 seconds left", "about 1 minute left", "about 2 minutes left"]);
  });
});
