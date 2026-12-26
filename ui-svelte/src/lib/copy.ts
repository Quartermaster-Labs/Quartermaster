/** Copies text; false when the browser would not. The clipboard API is missing on
 * a plain http address other than localhost, where the old way still works. */
export async function copyText(text: string): Promise<boolean> {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      return false;
    }
  }
  const box = document.createElement("textarea");
  box.value = text;
  box.style.cssText = "position:fixed;opacity:0";
  // Inside an open dialog, or its focus trap would take the focus back.
  const before = document.activeElement as HTMLElement | null;
  (before?.closest("[role=dialog]") ?? document.body).append(box);
  box.select();
  const ok = document.execCommand("copy");
  box.remove();
  before?.focus({ preventScroll: true });
  return ok;
}
