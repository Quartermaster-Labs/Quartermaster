// How much room a column really has, for the layouts inside it.
//
// `max-md:` and friends ask about the window. A page is what the side menu, the
// details panel and the interface size leave of it, so a rule about the window is
// wrong as soon as one of them changes. This marks the column itself, and the
// variants `narrow:`, `snug:` and `tight:` (index.css) read the mark.
//
// Not a CSS container query: engines that still give those layout containment make
// the column the frame of reference for `position: fixed`, and every dropdown in it
// would open in the wrong place.
const STEPS: [string, number][] = [
  ["narrow", 52],
  ["snug", 40],
  ["tight", 28],
];

/** The marks for a column of this many rem. */
export function roomOf(rem: number): string {
  return STEPS.filter(([, below]) => rem < below)
    .map(([name]) => name)
    .join(" ");
}

export function room(node: HTMLElement): { destroy(): void } {
  const measure = () => {
    // Hidden, it has no width; what it had still holds.
    if (node.offsetWidth) node.dataset.room = roomOf(node.offsetWidth / 16);
  };
  measure();
  const ro = new ResizeObserver(measure);
  ro.observe(node);
  return { destroy: () => ro.disconnect() };
}
