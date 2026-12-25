// The words in a stored request: what was asked last, and what came back.
import type { ReqRespCapture } from "./types";

export function decodeBody(body: string | null | undefined): string {
  if (!body) return "";
  try {
    return new TextDecoder().decode(Uint8Array.from(atob(body), (c) => c.charCodeAt(0)));
  } catch {
    return body;
  }
}

export interface SSEChat {
  reasoning: string;
  content: string;
}
export function parseSSEChat(text: string): SSEChat {
  const result: SSEChat = { reasoning: "", content: "" };
  for (const line of text.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed.startsWith("data: ")) continue;
    const data = trimmed.slice(6);
    if (data === "[DONE]") continue;
    try {
      const delta = JSON.parse(data).choices?.[0]?.delta;
      if (delta?.content) result.content += delta.content;
      if (delta?.reasoning_content) result.reasoning += delta.reasoning_content;
      if (delta?.reasoning) result.reasoning += delta.reasoning;
    } catch {
      // skip unparseable lines
    }
  }
  return result;
}

/** A message's content is a string, or parts of which some are text. */
function words(content: unknown): string {
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return "";
  return content.map((p) => (typeof p?.text === "string" ? p.text : "")).filter(Boolean).join("\n");
}
function json(s: string): Record<string, unknown> | null {
  try {
    const v = JSON.parse(s);
    return v && typeof v === "object" ? v : null;
  } catch {
    return null;
  }
}

export function asked(c: ReqRespCapture): string {
  const b = json(decodeBody(c.req_body));
  if (!b) return "";
  if (Array.isArray(b.messages)) {
    const last = [...b.messages].reverse().find((m) => m?.role === "user" && words(m.content));
    return last ? words(last.content).trim() : "";
  }
  const input = b.prompt ?? b.input ?? b.query ?? "";
  return (Array.isArray(input) ? input.filter((x) => typeof x === "string").join("\n") : typeof input === "string" ? input : "").trim();
}

export function answered(c: ReqRespCapture): string {
  const body = decodeBody(c.resp_body);
  const b = json(body);
  if (!b) return parseSSEChat(body).content.trim();
  const choice = (b.choices as { message?: { content?: unknown }; text?: string }[] | undefined)?.[0];
  const err = b.error as { message?: string } | string | undefined;
  return (words(choice?.message?.content) || choice?.text || words(b.content) || (typeof b.text === "string" ? b.text : "") || (typeof err === "string" ? err : (err?.message ?? ""))).trim();
}
