// Deletes a model's weights from disk. The server says what that removes (the same
// function the delete runs); it is spelled out and confirmed first.
import { deleteModelFiles, getModelDeletePlan } from "../stores/api";
import { askConfirmOption, notify } from "./confirm";
import { gbText } from "./cards";
import type { Model } from "./types";

const baseName = (p: string) => p.split(/[\\/]/).pop() ?? p;
const gb = (bytes: number) => gbText(bytes / 2 ** 30);
const fileList = (files: { path: string }[]) => files.map((f) => `• ${baseName(f.path)}`).join("\n");

/** Resolves true once the files are gone. */
export async function deleteModel(m: Model): Promise<boolean> {
  let plan;
  try {
    plan = await getModelDeletePlan(m.id);
  } catch (e) {
    await notify("Cannot delete this model", e instanceof Error ? e.message : String(e));
    return false;
  }
  const parts = [`Deletes from disk (${gb(plan.bytes)}):\n${fileList(plan.files)}`];
  parts.push(`Removes from the catalog: ${plan.removes.join(", ")}`);
  if (plan.running?.length) parts.push(`Unloads first: ${plan.running.join(", ")}`);
  if (plan.usedBy?.length) parts.push(`Also named by ${plan.usedBy.join(", ")} (e.g. as a draft model), which will lose it.`);
  // Companions (the quant's own mmproj) are offered as a tick box rather than
  // listed as kept; the server only offers files nothing else in the catalog
  // launches with, so a projector shared with a sibling quant never shows here.
  const companions = plan.companions ?? [];
  const kept = (plan.kept ?? []).filter((f) => !companions.some((c) => c.path === f.path));
  if (kept.length) parts.push(`Kept in the folder:\n${fileList(kept)}`);
  parts.push("This cannot be undone.");
  const extra = companions.reduce((n, f) => n + f.size, 0);
  const { ok, checked } = await askConfirmOption({
    title: `Delete ${baseName(plan.files[0]?.path ?? m.id)}?`,
    body: parts.join("\n\n"),
    option: companions.length ? { label: `Also delete (${gb(extra)}), unused by any other model:\n${fileList(companions)}` } : undefined,
    confirmLabel: `Delete ${gb(plan.bytes)}`,
    danger: true,
  });
  if (!ok) return false;
  try {
    await deleteModelFiles(m.id, checked);
    return true;
  } catch (e) {
    await notify("Delete failed", e instanceof Error ? e.message : String(e));
    return false;
  }
}
