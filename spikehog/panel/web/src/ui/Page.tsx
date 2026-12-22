import type { ComponentChildren } from 'preact';
import { RotateCw } from 'lucide-preact';

import { t } from '../i18n';

import { Alert } from './Alert';

export type PageHeaderProps = {
  readonly title: string;
  readonly subtitle: string;
  readonly children?: ComponentChildren;
};

export function PageHeader({ title, subtitle, children }: PageHeaderProps) {
  return (
    <header class="page-header">
      <div>
        <h1>{title}</h1>
        <p>{subtitle}</p>
      </div>
      {children !== undefined && <div class="page-actions">{children}</div>}
    </header>
  );
}

export type LoadErrorProps = { readonly text: string; readonly onRetry: () => void };

/** A part of a screen that could not load, with a retry. */
export function LoadError({ text, onRetry }: LoadErrorProps) {
  return (
    <div class="load-error">
      <Alert tone="error">{text}</Alert>
      <button type="button" class="button button-secondary" onClick={onRetry}>
        <RotateCw size={16} aria-hidden="true" />
        {t('app.retry')}
      </button>
    </div>
  );
}

/** A placeholder block while data loads. */
export function Skeleton({ height }: { readonly height: number }) {
  return <div class="skeleton" style={{ height: `${String(height)}px` }} aria-hidden="true" />;
}
