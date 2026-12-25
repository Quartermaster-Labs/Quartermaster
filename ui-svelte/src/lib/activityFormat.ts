// Formatting for request-log rows.
//
// These lived inside Activity.svelte until the dashboard grew a "Recent" band
// that renders the same records in miniature. Two views of one log must not
// drift on how they print a duration, so the pure formatters moved here — the
// split rule in ui-svelte/CLAUDE.md: non-reactive helpers leave the component,
// anything touching $state stays.

export function formatDuration(ms: number): string {
  return (ms / 1000).toFixed(2) + "s";
}

// "/v1/chat/completions" -> "chat/completions". The version prefix is the same
// on every row, so it is column width spent on nothing.
export function shortReqPath(path: string): string {
  return path.replace(/^\/?v1\//, "").replace(/^\//, "");
}
