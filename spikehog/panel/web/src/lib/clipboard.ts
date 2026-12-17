/**
 * Copies text; false when the browser does not let the page copy. The panel is usually opened over plain
 * http in the LAN, where browsers hide navigator.clipboard.
 */
export async function copyText(text: string): Promise<boolean> {
  if (!window.isSecureContext || !('clipboard' in navigator)) {
    return false;
  }

  try {
    await navigator.clipboard.writeText(text);

    return true;
  } catch {
    return false;
  }
}

/** Selects an element's text, so the user can copy it themselves. */
export function selectText(el: Element): void {
  getSelection()?.selectAllChildren(el);
}
