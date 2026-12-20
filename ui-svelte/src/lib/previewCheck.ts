// The config editor's preview must describe the launch the saved config runs.
//
// The editor resolves a tab's effective settings itself (a variant inherits the
// Default tab's spec, KV types, ...), separately from the Go generator that
// writes the real command. Those two resolvers have drifted before: a vision
// variant with a blank spec previewed WITHOUT the model-wide DFlash drafter,
// handed the drafter's VRAM to KV and promised a 924k window on a twin the
// generator launches at 217k. A unit test pins each inheritance rule we know
// about; this check catches the ones we do not, at runtime: while the form has
// no unsaved edits, the preview and the saved command describe the same launch,
// so any real disagreement is a bug in the editor, and it is shown as one.

/** What the served config's command launches (`saved` on the estimate). */
export interface SavedLaunch {
  ctx: number;
  spec?: string;
}

/** The slice of the estimate this check reads. */
export interface PreviewPlan {
  ctx: number;
  spec?: string;
  heldBackGB?: number;
}

// A window is "the same" within this much. The preview samples free VRAM live
// while the saved config was sized at the last regen, so small moves are noise;
// the failure this exists for was a 4x error.
const CTX_ABS_SLACK = 8192;
const CTX_REL_SLACK = 0.1;

// Drafter stages are what move VRAM between the drafter and the KV cache, so
// they are what has to agree. Lookup stages (ngram-*) cost nothing to size.
function draftStages(spec: string | undefined): string[] {
  return (spec ?? "")
    .split("+")
    .map((s) => s.trim())
    .filter((s) => s.startsWith("draft-"))
    .sort();
}

/**
 * Returns why the preview disagrees with the saved launch, or null when it
 * agrees (or there is nothing to compare). Only meaningful while the form has
 * no unsaved edits: with edits, a difference is the point of the preview.
 */
export function previewMismatch(plan: PreviewPlan, saved: SavedLaunch | undefined | null): string | null {
  if (!saved || !(saved.ctx > 0)) return null;
  // A held-back plan is deliberately smaller than the config (the last load
  // spilled); the editor already explains that one.
  if (plan.heldBackGB) return null;

  const want = draftStages(saved.spec);
  const got = draftStages(plan.spec);
  if (want.join("+") !== got.join("+")) {
    const fmt = (s: string[]) => (s.length ? s.join(" + ") : "no drafter");
    return `sized with ${fmt(got)}, but the saved launch runs ${fmt(want)}`;
  }

  const diff = Math.abs(plan.ctx - saved.ctx);
  if (diff > CTX_ABS_SLACK && diff / saved.ctx > CTX_REL_SLACK) {
    return `showing ${fmtK(plan.ctx)} context, but the saved launch is -c ${saved.ctx} (${fmtK(saved.ctx)})`;
  }
  return null;
}

function fmtK(n: number): string {
  return n >= 1024 ? `${Math.round(n / 1024)}k` : String(n);
}
