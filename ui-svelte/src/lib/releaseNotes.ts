// Release notes for the "What's new" popup: which releases to show, and how
// their markdown becomes HTML that is safe to {@html}.
//
// Pure helpers, no stores, so the window logic has a spec of its own
// (releaseNotes.test.ts). The popup has two windows onto one list:
//
//   - pending:   releases newer than the running build (an update is offered)
//   - installed: releases newer than the last version whose notes the user
//                was offered, up to and including the running one (the
//                "New in vX" chip after an update)

import { renderMarkdown } from "./markdown";
import { sanitizeHTML } from "./hubMarkdown";

export interface ReleaseNote {
  version: string;
  name: string;
  published_at: string;
  body: string;
  html_url: string;
}

/** [major, minor, patch], or null for anything but plain vX.Y.Z (dev, -rcN). */
export function parseSemver(v: string | undefined | null): [number, number, number] | null {
  const m = /^v?(\d+)\.(\d+)\.(\d+)$/.exec((v ?? "").trim());
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
}

/** Negative when a < b. Unparseable sorts below everything. */
export function compareSemver(a: string, b: string): number {
  const pa = parseSemver(a);
  const pb = parseSemver(b);
  if (!pa || !pb) return (pa ? 1 : 0) - (pb ? 1 : 0);
  for (let i = 0; i < 3; i++) if (pa[i] !== pb[i]) return pa[i] - pb[i];
  return 0;
}

/** Releases with after < version <= upTo, newest first (input order kept). */
export function notesBetween(notes: ReleaseNote[], after: string, upTo?: string): ReleaseNote[] {
  if (!parseSemver(after)) return [];
  return notes.filter(
    (n) => compareSemver(n.version, after) > 0 && (upTo === undefined || compareSemver(n.version, upTo) <= 0),
  );
}

/**
 * Whether the post-update chip should show: the running build is a release,
 * the user has been on an earlier one, and has not yet opened its notes.
 * A first run (no `seen`) shows nothing: there is no "before" to compare.
 */
export function showInstalledChip(current: string, seen: string | null): boolean {
  return !!seen && !!parseSemver(current) && !!parseSemver(seen) && compareSemver(current, seen) > 0;
}

/**
 * Turns the bare `#123` PR references the release body carries into links,
 * the way GitHub's own page does. Code spans and existing links are left
 * alone, since rewriting inside them would corrupt them.
 */
export function linkPullRefs(md: string, repoURL: string): string {
  if (!repoURL) return md;
  return md
    .split(/(`[^`]*`|\[[^\]]*\]\([^)]*\))/)
    .map((part, i) => (i % 2 ? part : part.replace(/(^|[\s(])#(\d+)\b/g, `$1[#$2](${repoURL}/pull/$2)`)))
    .join("");
}

/** "https://github.com/o/r/releases/tag/v1" -> "https://github.com/o/r". */
export function repoURLOf(htmlURL: string): string {
  const m = /^(https:\/\/github\.com\/[^/]+\/[^/]+)\//.exec(htmlURL ?? "");
  return m ? m[1] : "";
}

/**
 * Markdown -> sanitized HTML. The body comes off the network, so it goes
 * through the same allowlist sanitizer as a Hugging Face model card; it keeps
 * <details>/<summary>, which is how the release notes fold their commit list.
 */
export function renderReleaseNote(note: ReleaseNote): string {
  const body = (note.body ?? "").trim();
  if (!body) return "";
  return sanitizeHTML(renderMarkdown(linkPullRefs(body, repoURLOf(note.html_url))), "");
}
