import type { ComponentChildren } from 'preact';

import { num } from '../lib/format';

export interface Segment<T extends string> {
  readonly value: T;
  readonly label: string;
  readonly count?: number | null;
  /** Shown instead of the label, which stays as the button's name and tooltip. */
  readonly icon?: ComponentChildren;
}

export type SegmentedProps<T extends string> = {
  readonly label: string;
  readonly value: T;
  readonly options: readonly Segment<T>[];
  readonly onChange: (v: T) => void;
};

/** Filter tabs: a group of toggle buttons, one pressed. */
export function Segmented<T extends string>({ label, value, options, onChange }: SegmentedProps<T>) {
  return (
    <div class="segmented" role="group" aria-label={label}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          class="segment"
          aria-pressed={o.value === value}
          {...(o.icon === undefined ? {} : { 'aria-label': o.label, title: o.label })}
          onClick={() => {
            onChange(o.value);
          }}
        >
          {o.icon ?? o.label}
          {o.count !== undefined && o.count !== null && <span class="segment-count">{num(o.count)}</span>}
        </button>
      ))}
    </div>
  );
}
