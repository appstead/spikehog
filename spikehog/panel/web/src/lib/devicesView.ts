/** How the devices screen lays its devices out: tiles, at most two or four in a row, or a list. */
export type DevicesView = 'two' | 'four' | 'list';

const key = 'spikehog.devicesView';

/** The view picked in this browser; four in a row until one is. */
export function storedDevicesView(): DevicesView {
  let v: string | null;
  try {
    v = localStorage.getItem(key);
  } catch {
    return 'four';
  }

  return v === 'two' || v === 'list' ? v : 'four';
}

export function rememberDevicesView(view: DevicesView): void {
  try {
    localStorage.setItem(key, view);
  } catch {
    // private mode: the choice lasts until the page reloads
  }
}
