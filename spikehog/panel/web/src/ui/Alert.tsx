import type { ComponentChildren } from 'preact';
import { Info, ShieldAlert } from 'lucide-preact';

export type AlertProps = {
  readonly tone: 'info' | 'error';
  readonly id?: string;
  readonly children: ComponentChildren;
};

export function Alert({ tone, id, children }: AlertProps) {
  return (
    <div class={`alert alert-${tone}`} id={id} role={tone === 'error' ? 'alert' : undefined}>
      {tone === 'error' ? <ShieldAlert size={16} aria-hidden="true" /> : <Info size={16} aria-hidden="true" />}
      <div>{children}</div>
    </div>
  );
}
