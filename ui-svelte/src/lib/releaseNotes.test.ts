import { describe, expect, it } from "vitest";
import { compareSemver, linkPullRefs, notesBetween, repoURLOf, showInstalledChip, type ReleaseNote } from "./releaseNotes";

const note = (version: string): ReleaseNote => ({ version, name: version, published_at: "", body: "", html_url: "" });
const list = ["v1.16.0", "v1.15.1", "v1.15.0", "v1.14.10", "v1.14.0"].map(note);

describe("releaseNotes", () => {
  it("compares numerically, not lexically", () => {
    expect(compareSemver("v1.14.10", "v1.14.9")).toBeGreaterThan(0);
    expect(compareSemver("v1.2.0", "v1.2.0")).toBe(0);
  });

  it("pending window: everything newer than running", () => {
    expect(notesBetween(list, "v1.15.0").map((n) => n.version)).toEqual(["v1.16.0", "v1.15.1"]);
  });

  it("installed window: after last-seen, up to running", () => {
    expect(notesBetween(list, "v1.14.0", "v1.15.0").map((n) => n.version)).toEqual(["v1.15.0", "v1.14.10"]);
  });

  it("a dev build has no window", () => {
    expect(notesBetween(list, "local_abc123")).toEqual([]);
  });

  it("chip only after a real upgrade", () => {
    expect(showInstalledChip("v1.15.0", "v1.14.0")).toBe(true);
    expect(showInstalledChip("v1.15.0", null)).toBe(false);
    expect(showInstalledChip("v1.15.0", "v1.15.0")).toBe(false);
    expect(showInstalledChip("local_abc", "v1.14.0")).toBe(false);
  });

  it("links bare PR refs but not inside code or existing links", () => {
    const repo = "https://github.com/o/r";
    expect(linkPullRefs("fix (#12) and #3", repo)).toBe(
      `fix ([#12](${repo}/pull/12)) and [#3](${repo}/pull/3)`,
    );
    expect(linkPullRefs("`#5` [x #6](http://a)", repo)).toBe("`#5` [x #6](http://a)");
    expect(linkPullRefs("color#7", repo)).toBe("color#7");
  });

  it("derives the repo from a release URL", () => {
    expect(repoURLOf("https://github.com/o/r/releases/tag/v1.0.0")).toBe("https://github.com/o/r");
    expect(repoURLOf("")).toBe("");
  });
});
