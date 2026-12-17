import { num } from '../lib/format';

export interface Segment<T extends string> {
  readonly value: T;
  readonly label: string;
  readonly count?: number | null;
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
          onClick={() => {
            onChange(o.value);
          }}
        >
          {o.label}
          {o.count !== undefined && o.count !== null && <span class="segment-count">{num(o.count)}</span>}
        </button>
      ))}
    </div>
  );
}
