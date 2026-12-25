// Moves an element into another part of the page while its component keeps owning
// it: a form's Save button in the page's first row.
export function teleport(node: HTMLElement, target: HTMLElement | undefined) {
  const move = (t: HTMLElement | undefined) => t && t.appendChild(node);
  move(target);
  return { update: move, destroy: () => node.remove() };
}
