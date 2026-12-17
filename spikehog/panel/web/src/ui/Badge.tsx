import type { ComponentChildren } from 'preact';

export type Tone = 'allowed' | 'blocked' | 'warning' | 'cached' | 'brand' | 'neutral';

export type BadgeProps = { readonly tone: Tone; readonly children: ComponentChildren };

export function Badge({ tone, children }: BadgeProps) {
  return <span class={`badge badge-${tone}`}>{children}</span>;
}
