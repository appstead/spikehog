import type { ComponentChildren } from 'preact';
import { Check } from 'lucide-preact';

import { t } from '../i18n';
import type { Key } from '../i18n';

import { Logo } from './Logo';

const steps: readonly Key[] = ['wizard.stepPassword', 'wizard.stepRouter', 'wizard.stepCheck'];

export type WizardStep = 0 | 1 | 2;

export type WizardProps = {
  readonly step: WizardStep;
  readonly children: ComponentChildren;
};

/** The first-run page: logo, the three steps, then the step's card. */
export function Wizard({ step, children }: WizardProps) {
  return (
    <main class="wizard">
      <header class="wizard-top">
        <Logo />
        <ol class="stepper" aria-label={t('nav.welcome')}>
          {steps.map((name, i) => (
            <li
              key={name}
              class={i === step ? 'step step-current' : i < step ? 'step step-done' : 'step'}
              aria-current={i === step ? 'step' : undefined}
            >
              <span class="step-circle">{i < step ? <Check size={14} aria-label={t('wizard.done')} /> : i + 1}</span>
              {t(name)}
            </li>
          ))}
        </ol>
        <span class="wizard-count">{t('wizard.count', { step: step + 1 })}</span>
      </header>
      {children}
    </main>
  );
}
