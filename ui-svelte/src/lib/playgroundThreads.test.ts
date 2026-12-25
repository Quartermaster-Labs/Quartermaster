import { beforeEach, describe, expect, it } from "vitest";
import { get } from "svelte/store";
import { activeChatId, chatSessions } from "../stores/chatHistory";
import { activeImageChatId, imageSessions } from "../stores/imageHistory";
import { byDay, chatsSaying, isThreadKind, threadThumb, THREADS } from "./playgroundThreads";

const chat = (id: string, text = "hi", updatedAt = 0) => ({ id, title: `T-${id}`, updatedAt, messages: [{ role: "user" as const, content: text }] });

describe("playgroundThreads", () => {
  beforeEach(() => {
    chatSessions.set([chat("a", "a story about a red balloon"), chat("b")]);
    activeChatId.set("a");
  });

  it("opens an empty thread once, then reuses it", () => {
    THREADS.chat.open();
    const id = get(activeChatId);
    expect(get(chatSessions).map((s) => s.id)).toEqual([id, "a", "b"]);
    THREADS.chat.open();
    expect(get(chatSessions)).toHaveLength(3);
  });

  it("deleting the open thread opens another; deleting a different one does not move you", () => {
    THREADS.chat.remove("b");
    expect(get(activeChatId)).toBe("a");
    THREADS.chat.remove("a");
    expect(get(chatSessions)).toHaveLength(1);
    expect(get(activeChatId)).toBe(get(chatSessions)[0].id);
    expect(get(chatSessions)[0].messages).toEqual([]);
  });

  it("two empty threads do not share their list", () => {
    THREADS.images.open();
    const s = get(imageSessions)[0];
    s.turns = [...s.turns, { prompt: "x", refs: [], images: ["one", "two"] }];
    imageSessions.update((a) => a);
    THREADS.images.open();
    expect(get(imageSessions).find((x) => x.id === get(activeImageChatId))?.turns).toEqual([]);
    expect(threadThumb("images", s.id)).toBe("one");
  });

  it("finds what was said, not only what a chat is called", () => {
    expect(chatsSaying("red ball")).toEqual([{ id: "a", title: "T-a", around: "a story about a red balloon" }]);
    expect(chatsSaying("re")).toEqual([]);
  });

  it("groups by day, newest first, without empty groups", () => {
    const now = new Date(2026, 11, 25, 12).getTime();
    const h = 3_600_000;
    const g = byDay([chat("old", "", now - 900 * h), chat("t1", "", now - 5 * h), chat("t2", "", now - h), chat("y", "", now - 20 * h)], now);
    expect(g.map((x) => [x.label, x.rows.map((r) => r.id)])).toEqual([["Today", ["t2", "t1"]], ["Yesterday", ["y"]], ["Older", ["old"]]]);
  });

  it("knows which tabs keep threads", () => {
    expect(isThreadKind("3d")).toBe(true);
    expect(isThreadKind("audio")).toBe(false);
  });
});
