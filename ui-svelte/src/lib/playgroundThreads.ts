import { derived, get, type Readable, type Writable } from "svelte/store";
import { chatSessions, activeChatId, generatingChatId, newChatId } from "../stores/chatHistory";
import { imageSessions, activeImageChatId, generatingImageChatId, newImageChatId } from "../stores/imageHistory";
import { videoSessions, activeVideoChatId, generatingVideoChatId, newVideoChatId } from "../stores/videoHistory";
import { threeDSessions, activeThreeDChatId, generatingThreeDChatId, newThreeDChatId } from "../stores/threeDHistory";
import { speechSessions, activeSpeechChatId, generatingSpeechChatId, newSpeechChatId } from "../stores/speechHistory";
import { musicSessions, activeMusicChatId, generatingMusicChatId, newMusicChatId } from "../stores/musicHistory";
import { getTextContent } from "./types";

// Every kind of saved thread the playground keeps, behind one shape: the side
// menu lists them, search looks through them, New and Delete act on them. Pure
// store ops: each pane reacts to its active id and loads its own working state.
// Transcription and Decisions keep no threads and are not here.
export type ThreadKind = "chat" | "images" | "video" | "3d" | "speech" | "music";

interface Session {
  id: string;
  title: string;
  updatedAt: number;
}
interface Kind {
  /** "Delete this ___?" */
  noun: string;
  active: Writable<string>;
  generating: Readable<string | null>;
  list: Readable<readonly Session[]>;
  /** Threads with nothing in them yet: open in a pane, not worth a row. */
  blank: Readable<ReadonlySet<string>>;
  /** Opens an empty thread, reusing the open one if it is still empty. */
  open: () => void;
  remove: (id: string) => void;
}

function kind<S extends Session>(o: {
  noun: string;
  title: string;
  sessions: Writable<S[]>;
  active: Writable<string>;
  generating: Readable<string | null>;
  id: () => string;
  /** The empty part of a new thread, and the test for one. */
  blank: () => Omit<S, keyof Session>;
  isBlank: (s: S) => boolean;
}): Kind {
  const fresh = () => ({ ...o.blank(), id: o.id(), title: o.title, updatedAt: Date.now() }) as S;
  return {
    noun: o.noun,
    active: o.active,
    generating: o.generating,
    list: o.sessions,
    blank: derived(o.sessions, (all) => new Set(all.filter((s) => o.isBlank(s) && !(s as { titled?: boolean }).titled).map((s) => s.id))),
    open() {
      const cur = get(o.sessions).find((s) => s.id === get(o.active));
      if (cur && o.isBlank(cur)) return;
      const s = fresh();
      o.sessions.update((all) => [s, ...all]);
      o.active.set(s.id);
    },
    remove(id) {
      const left = get(o.sessions).filter((s) => s.id !== id);
      // There is always an open thread, so the last one leaves an empty one behind.
      if (!left.length) left.push(fresh());
      o.sessions.set(left);
      if (id === get(o.active)) o.active.set(left[0].id);
    },
  };
}

const noTurns = (s: { turns: unknown[] }) => s.turns.length === 0;

export const THREADS: Record<ThreadKind, Kind> = {
  chat: kind({
    noun: "chat",
    title: "New chat",
    sessions: chatSessions,
    active: activeChatId,
    generating: generatingChatId,
    id: newChatId,
    blank: () => ({ messages: [] }),
    isBlank: (s) => s.messages.length === 0,
  }),
  images: kind({ noun: "picture", title: "New image", sessions: imageSessions, active: activeImageChatId, generating: generatingImageChatId, id: newImageChatId, blank: () => ({ turns: [] }), isBlank: noTurns }),
  video: kind({ noun: "video", title: "New video", sessions: videoSessions, active: activeVideoChatId, generating: generatingVideoChatId, id: newVideoChatId, blank: () => ({ turns: [] }), isBlank: noTurns }),
  "3d": kind({ noun: "3D model", title: "New mesh", sessions: threeDSessions, active: activeThreeDChatId, generating: generatingThreeDChatId, id: newThreeDChatId, blank: () => ({ turns: [] }), isBlank: noTurns }),
  speech: kind({ noun: "recording", title: "New speech", sessions: speechSessions, active: activeSpeechChatId, generating: generatingSpeechChatId, id: newSpeechChatId, blank: () => ({ turns: [] }), isBlank: noTurns }),
  music: kind({ noun: "track", title: "New music", sessions: musicSessions, active: activeMusicChatId, generating: generatingMusicChatId, id: newMusicChatId, blank: () => ({ turns: [] }), isBlank: noTurns }),
};

export const isThreadKind = (tab: string): tab is ThreadKind => tab in THREADS;

export const newChat = THREADS.chat.open;
export const newSpeechChat = THREADS.speech.open;
export const newMusicChat = THREADS.music.open;

/** The newest picture of a thread; a 3D thread shows the photo it was made from,
 *  since a mesh cannot be drawn without spending a WebGL context on the row. */
export function threadThumb(k: ThreadKind, id: string): string {
  if (k === "images") {
    const turns = get(imageSessions).find((s) => s.id === id)?.turns ?? [];
    return turns.findLast((t) => t.images.length)?.images[0] ?? "";
  }
  if (k === "3d") return get(threeDSessions).find((s) => s.id === id)?.turns.findLast((t) => t.image)?.image ?? "";
  return "";
}

/** Chats that mention something, with the words around the first mention. */
export function chatsSaying(needle: string, limit = 20): { id: string; title: string; around: string }[] {
  const q = needle.toLowerCase();
  if (q.length < 3) return [];
  const out: { id: string; title: string; around: string }[] = [];
  for (const s of [...get(chatSessions)].sort((a, b) => b.updatedAt - a.updatedAt)) {
    if (s.title.toLowerCase().includes(q)) continue;
    for (const m of s.messages) {
      const text = getTextContent(m.content);
      const i = text.toLowerCase().indexOf(q);
      if (i < 0) continue;
      out.push({ id: s.id, title: s.title, around: text.slice(Math.max(0, i - 24), i + q.length + 24).replace(/\s+/g, " ").trim() });
      break;
    }
    if (out.length >= limit) break;
  }
  return out;
}

// "3m ago" / "2h ago" / "Mon" / "Sep 3": compact enough for a meta line.
export function relTime(ts: number, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - ts) / 1000));
  if (s < 60) return "just now";
  const m = Math.round(s / 60);
  if (m < 60) return `${m}m ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h}h ago`;
  const d = Math.round(h / 24);
  if (d < 7) return `${d}d ago`;
  return new Date(ts).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

// Which group of the side menu a thread is in, by calendar day rather than rolling hours.
export type DayBucket = "Today" | "Yesterday" | "Last 7 days" | "Older";
const BUCKETS: DayBucket[] = ["Today", "Yesterday", "Last 7 days", "Older"];
export function dayBucket(ts: number, now = Date.now()): DayBucket {
  const start = new Date(now);
  start.setHours(0, 0, 0, 0);
  const day = 86_400_000;
  if (ts >= start.getTime()) return "Today";
  if (ts >= start.getTime() - day) return "Yesterday";
  if (ts >= start.getTime() - 6 * day) return "Last 7 days";
  return "Older";
}

export function byDay<S extends Session>(rows: readonly S[], now = Date.now()): { label: DayBucket; rows: S[] }[] {
  const sorted = [...rows].sort((a, b) => b.updatedAt - a.updatedAt);
  return BUCKETS.map((label) => ({ label, rows: sorted.filter((s) => dayBucket(s.updatedAt, now) === label) })).filter((g) => g.rows.length);
}
