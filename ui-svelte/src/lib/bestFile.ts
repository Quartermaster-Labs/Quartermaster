// Which of a repo's files to offer first, and what to call them.
import { verdictFor, type FileOption, type HubEstimate } from "./hubApi";

/** A file that goes with a model and is none itself: a drafter that guesses ahead,
 *  a table made while shrinking it. Named so by every publisher. */
export const isHelper = (f: Pick<FileOption, "label">): boolean => /^(?:mtp|d?flash\d*|dspark|draft(?:er)?|imatrix)[-_.]|[-_.](?:imatrix|dflash\d*|dspark|drafter)[-_.]/i.test(f.label);

/** A window too small to hold a real conversation is no reason to pick the bigger file. */
const ENOUGH_CTX = 32_768;

/** Mixture-of-experts models say so in their name ("35B-A3B"). Each word uses a small
 *  part of them, so they stay quick with some of it in main memory. */
const isMoe = (repo: string): boolean => /(?:^|[-_ ])A\d+(?:\.\d+)?B(?:[-_ .]|$)/i.test(repo);

export interface BestFile {
  file: FileOption;
  /** All of it runs on the card. */
  whole: boolean;
}

/**
 * The largest file that runs entirely on the card with a usable context: larger is
 * more accurate, and past the card things get slow. When none does, the largest that
 * goes over it only so far, never the most squeezed one just for being smallest.
 */
export function bestFile(files: readonly FileOption[], estimates: Readonly<Record<string, HubEstimate>>, targetGB: number, repo = ""): BestFile | undefined {
  const models = files.filter((f) => !f.projector && !f.aux && !isHelper(f) && f.sizeBytes > 0).sort((a, b) => a.sizeBytes - b.sizeBytes);
  const of = (f: FileOption): "card" | "tight" | "partly" | "no" => {
    const e = estimates[f.group];
    if (e && !e.err) return !e.fits ? "no" : e.offload ? "partly" : e.atMax || e.ctx >= ENOUGH_CTX ? "card" : "tight";
    const v = verdictFor(f.sizeBytes, targetGB);
    return v === "fits" ? "card" : v === "spills" ? "partly" : v === "unknown" ? "tight" : "no";
  };
  const by = (k: string) => models.filter((f) => of(f) === k);
  const whole = by("card").at(-1) ?? by("tight")[0];
  if (whole) return { file: whole, whole: true };
  const over = targetGB * (isMoe(repo) ? 1.4 : 1.15) * 2 ** 30;
  const partly = by("partly");
  const file = partly.filter((f) => f.sizeBytes <= over).at(-1) ?? partly[0];
  return file && { file, whole: false };
}

/** "Qwen4-35B-A3B-UD-IQ4_XS.gguf" in the repo "Qwen4-35B-A3B-GGUF" -> "UD-IQ4_XS". */
export function shortFile(label: string, repo: string): string {
  const bare = label.replace(/\.gguf$/i, "").replace(/-\d{5}-of-\d{5}$/, "");
  const stem = repo.replace(/[-_.]?gguf$/i, "");
  if (stem && bare.toLowerCase().startsWith(stem.toLowerCase())) return bare.slice(stem.length).replace(/^[-_.]+/, "") || bare;
  return bare;
}

/** A repo's name as a title: without the file format every one of them carries. */
export function repoTitle(name: string): string {
  return name.replace(/[-_.]?gguf$/i, "").replace(/[-_]+/g, " ").trim() || name;
}
