import type { ToolDef, CreatedFile } from "./types";
import { isNative } from "./native";
import { isEmbedded } from "./embed";

// Files the assistant creates with create_file (dispatched server-side in
// internal/server/turnsfiles.go). The server stores the file under the user's
// media dir and records it as a "file" card on the turn; this module renders
// the card's actions.
//
// Always advertised with the other assistant tools: it is one schema, and a
// model cannot offer a file it has no tool for. Like every tool, its bytes sit
// in the KV-stable prefix, so the description below must not change casually.
export const CREATE_FILE_TOOL: ToolDef = {
  type: "function",
  function: {
    name: "create_file",
    description:
      "Create a file the user can open, save or paste elsewhere. It is attached under your reply. Use it when the user asks for a file or document (a PDF, a report, a page, a CSV export), or when the output is a standalone document they will want to keep; answer normally otherwise. Formats: md, html, pdf (write the content as Markdown or HTML, it is rendered for you), txt, csv, json. Do not repeat the file's contents in your reply.",
    parameters: {
      type: "object",
      properties: {
        filename: { type: "string", description: "File name with extension, e.g. \"trip-plan.pdf\" or \"notes.md\"" },
        content: { type: "string", description: "The full file content. For pdf: Markdown or a complete HTML document." },
        format: { type: "string", enum: ["md", "html", "pdf", "txt", "csv", "json"], description: "Optional; taken from the filename's extension when omitted" },
      },
      required: ["filename", "content"],
    },
  },
};

export type { CreatedFile };

/**
 * The app window (or a playground tab inside it) runs on the same machine as
 * the server, so opening and copying can be done by the OS. A plain browser
 * may be on a phone, so it gets browser behaviour instead.
 */
export const inApp = isNative || isEmbedded;

/** Text formats copy as their text; a PDF copies as a file (in-app) or downloads. */
export function copiesAsText(f: CreatedFile): boolean {
  return f.format !== "pdf";
}

/** URL for viewing in a browser tab. Markdown is served rendered. */
export function viewUrl(f: CreatedFile): string {
  const q = new URLSearchParams({ name: f.name });
  if (f.format === "md") q.set("render", "1");
  return `${f.url}?${q}`;
}

export function downloadUrl(f: CreatedFile): string {
  return `${f.url}?${new URLSearchParams({ name: f.name, download: "1" })}`;
}

// JSON body on purpose: it forces a CORS preflight, which is half of what keeps
// another web page from driving these endpoints (filesapi.go).
async function fileAction(path: string, f: CreatedFile): Promise<boolean> {
  try {
    const r = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ url: f.url, name: f.name }),
    });
    return r.ok;
  } catch {
    return false;
  }
}

/**
 * Open the file. In the app: the OS default app (the server renders .md to an
 * HTML copy when nothing is associated with .md). Elsewhere, or if the server
 * refuses: a browser tab.
 */
export async function openCreatedFile(f: CreatedFile): Promise<void> {
  if (inApp && (await fileAction("/api/files/open", f))) return;
  window.open(viewUrl(f), "_blank", "noopener");
}

/**
 * Copy the file. Text formats copy their text everywhere. A PDF goes on the
 * clipboard as a FILE in the app (pastes into a chat or a folder as itself);
 * elsewhere the caller offers a download instead, so this returns false.
 */
export async function copyCreatedFile(f: CreatedFile): Promise<boolean> {
  if (copiesAsText(f)) {
    try {
      const r = await fetch(f.url);
      if (!r.ok) return false;
      await navigator.clipboard.writeText(await r.text());
      return true;
    } catch {
      return false;
    }
  }
  return inApp ? fileAction("/api/files/clipboard", f) : false;
}

export function formatSize(n: number): string {
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) return `${Math.round(n / (1 << 10))} KB`;
  return `${n} B`;
}
