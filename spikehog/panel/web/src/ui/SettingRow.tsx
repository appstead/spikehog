import type { ComponentChildren } from 'preact';

/** One setting on a settings card: its title and explanation, and its control on the right. */
export function SettingRow({ title, text, children }: { readonly title: string; readonly text: string; readonly children: ComponentChildren }) {
  return (
    <div class="setting-row">
      <div>
        <p class="setting-title">{title}</p>
        <p class="setting-text">{text}</p>
      </div>
      <div class="setting-control">{children}</div>
    </div>
  );
}

export function Toggle(props: { readonly label: string; readonly on: boolean; readonly disabled: boolean; readonly onChange: (on: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      class="switch"
      aria-checked={props.on}
      aria-label={props.label}
      disabled={props.disabled}
      onClick={() => {
        props.onChange(!props.on);
      }}
    >
      <span class="switch-thumb" />
    </button>
  );
}
