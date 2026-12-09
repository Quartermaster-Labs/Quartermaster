import { describe, it, expect } from "vitest";
import { extractYouTubeIds, findYouTubeLinks, removeYouTubeLinks, MAX_UNFURLS } from "./youtube";

describe("extractYouTubeIds", () => {
  it("finds a watch link mid-sentence", () => {
    expect(extractYouTubeIds("look at https://www.youtube.com/watch?v=dQw4w9WgXcQ ok")).toEqual(["dQw4w9WgXcQ"]);
  });

  it("handles youtu.be, shorts, embed, live and nocookie", () => {
    expect(extractYouTubeIds("https://youtu.be/dQw4w9WgXcQ")).toEqual(["dQw4w9WgXcQ"]);
    expect(extractYouTubeIds("https://www.youtube.com/shorts/dQw4w9WgXcQ")).toEqual(["dQw4w9WgXcQ"]);
    expect(extractYouTubeIds("https://www.youtube.com/embed/dQw4w9WgXcQ")).toEqual(["dQw4w9WgXcQ"]);
    expect(extractYouTubeIds("https://www.youtube.com/live/dQw4w9WgXcQ")).toEqual(["dQw4w9WgXcQ"]);
    expect(extractYouTubeIds("https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ")).toEqual(["dQw4w9WgXcQ"]);
  });

  it("finds v= when it is not the first query param", () => {
    expect(extractYouTubeIds("https://www.youtube.com/watch?list=PL123&v=dQw4w9WgXcQ")).toEqual(["dQw4w9WgXcQ"]);
  });

  it("keeps a link with a timestamp suffix", () => {
    expect(extractYouTubeIds("https://youtu.be/dQw4w9WgXcQ?t=42")).toEqual(["dQw4w9WgXcQ"]);
  });

  it("dedupes repeats but keeps order", () => {
    const text = "https://youtu.be/aaaaaaaaaaa and https://youtu.be/bbbbbbbbbbb and https://youtu.be/aaaaaaaaaaa";
    expect(extractYouTubeIds(text)).toEqual(["aaaaaaaaaaa", "bbbbbbbbbbb"]);
  });

  it("caps at MAX_UNFURLS", () => {
    const text = ["aaaaaaaaaaa", "bbbbbbbbbbb", "ccccccccccc", "ddddddddddd"]
      .map((id) => `https://youtu.be/${id}`)
      .join(" ");
    expect(extractYouTubeIds(text)).toHaveLength(MAX_UNFURLS);
  });

  it("ignores non-video youtube URLs and lookalikes", () => {
    expect(extractYouTubeIds("https://www.youtube.com/@someChannel")).toEqual([]);
    expect(extractYouTubeIds("https://www.youtube.com/results?search_query=cats")).toEqual([]);
    expect(extractYouTubeIds("https://vimeo.com/watch?v=dQw4w9WgXcQ")).toEqual([]);
    // A bare id in prose is NOT a link — the tool accepts one, a message doesn't.
    expect(extractYouTubeIds("the video id is dQw4w9WgXcQ")).toEqual([]);
  });

  it("does not truncate a longer id-like token to 11 chars", () => {
    expect(extractYouTubeIds("https://youtu.be/dQw4w9WgXcQextra")).toEqual([]);
  });

  it("returns empty for empty input", () => {
    expect(extractYouTubeIds("")).toEqual([]);
  });
});

describe("findYouTubeLinks", () => {
  const slice = (text: string) => findYouTubeLinks(text).map((l) => text.slice(l.start, l.end));

  it("returns the offsets of the whole url", () => {
    const text = "look at https://www.youtube.com/watch?v=dQw4w9WgXcQ ok";
    expect(findYouTubeLinks(text)).toEqual([{ id: "dQw4w9WgXcQ", start: 8, end: 51 }]);
    expect(slice(text)).toEqual(["https://www.youtube.com/watch?v=dQw4w9WgXcQ"]);
  });

  it("finds several links, each occurrence, uncapped and not deduped", () => {
    const ids = ["aaaaaaaaaaa", "bbbbbbbbbbb", "ccccccccccc", "ddddddddddd", "aaaaaaaaaaa"];
    const text = ids.map((id) => `https://youtu.be/${id}`).join("\n");
    expect(findYouTubeLinks(text).map((l) => l.id)).toEqual(ids);
    expect(slice(text)).toEqual(ids.map((id) => `https://youtu.be/${id}`));
  });

  it("includes the query string and fragment", () => {
    expect(slice("go https://youtu.be/dQw4w9WgXcQ?t=42&si=abc#x now")).toEqual(["https://youtu.be/dQw4w9WgXcQ?t=42&si=abc#x"]);
    expect(slice("https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=10s")).toEqual(["https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=10s"]);
    expect(slice("https://www.youtube.com/watch?list=PL123&v=dQw4w9WgXcQ")).toEqual(["https://www.youtube.com/watch?list=PL123&v=dQw4w9WgXcQ"]);
  });

  it("leaves trailing sentence punctuation out of the span", () => {
    expect(slice("watch https://youtu.be/dQw4w9WgXcQ.")).toEqual(["https://youtu.be/dQw4w9WgXcQ"]);
    expect(slice("(see https://youtu.be/dQw4w9WgXcQ)")).toEqual(["https://youtu.be/dQw4w9WgXcQ"]);
    expect(slice("(see https://youtu.be/dQw4w9WgXcQ).")).toEqual(["https://youtu.be/dQw4w9WgXcQ"]);
    expect(slice("really? https://youtu.be/dQw4w9WgXcQ?!")).toEqual(["https://youtu.be/dQw4w9WgXcQ"]);
    expect(slice("https://youtu.be/dQw4w9WgXcQ?t=42.")).toEqual(["https://youtu.be/dQw4w9WgXcQ?t=42"]);
  });

  it("does not let one span swallow the next link", () => {
    const text = "https://youtu.be/aaaaaaaaaaa,https://youtu.be/bbbbbbbbbbb";
    expect(slice(text)).toEqual(["https://youtu.be/aaaaaaaaaaa", "https://youtu.be/bbbbbbbbbbb"]);
  });

  it("ignores non-video youtube URLs, lookalikes and empty input", () => {
    expect(findYouTubeLinks("https://www.youtube.com/@someChannel")).toEqual([]);
    expect(findYouTubeLinks("https://www.youtube.com/results?search_query=cats")).toEqual([]);
    expect(findYouTubeLinks("https://youtu.be/dQw4w9WgXcQextra")).toEqual([]);
    expect(findYouTubeLinks("the video id is dQw4w9WgXcQ")).toEqual([]);
    expect(findYouTubeLinks("")).toEqual([]);
  });

  it("agrees with extractYouTubeIds", () => {
    const text = "a https://youtu.be/aaaaaaaaaaa b https://youtu.be/bbbbbbbbbbb c https://youtu.be/aaaaaaaaaaa";
    expect(extractYouTubeIds(text)).toEqual(["aaaaaaaaaaa", "bbbbbbbbbbb"]);
  });
});

describe("removeYouTubeLinks", () => {
  const A = "https://youtu.be/aaaaaaaaaaa";
  it("keeps a single space where a mid-sentence link was", () => {
    expect(removeYouTubeLinks(`summarize ${A} please`, "aaaaaaaaaaa")).toBe("summarize please");
  });
  it("drops the gap when the link led or ended the text", () => {
    expect(removeYouTubeLinks(`${A} summarize this`, "aaaaaaaaaaa")).toBe("summarize this");
    expect(removeYouTubeLinks(`summarize this ${A}`, "aaaaaaaaaaa")).toBe("summarize this");
    expect(removeYouTubeLinks(`first line ${A}\nsecond`, "aaaaaaaaaaa")).toBe("first line\nsecond");
    expect(removeYouTubeLinks(`first\n${A} second`, "aaaaaaaaaaa")).toBe("first\nsecond");
  });
  it("removes every occurrence of the id and leaves other links alone", () => {
    const B = "https://youtu.be/bbbbbbbbbbb";
    expect(removeYouTubeLinks(`${A} and ${B} and ${A}.`, "aaaaaaaaaaa")).toBe(`and ${B} and .`);
  });
  it("is a no-op when the id is not present", () => {
    expect(removeYouTubeLinks("hello", "aaaaaaaaaaa")).toBe("hello");
  });
});
