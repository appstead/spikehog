import type { ComponentChildren } from 'preact';
import { Check } from 'lucide-preact';

import { Logo } from './Logo';

const steps = ['Пароль', 'Роутер', 'Перевірка'] as const;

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
        <ol class="stepper" aria-label="Перший запуск">
          {steps.map((name, i) => (
            <li
              key={name}
              class={i === step ? 'step step-current' : i < step ? 'step step-done' : 'step'}
              aria-current={i === step ? 'step' : undefined}
            >
              <span class="step-circle">{i < step ? <Check size={14} aria-label="готово" /> : i + 1}</span>
              {name}
            </li>
          ))}
        </ol>
        <span class="wizard-count">Крок {step + 1} з 3</span>
      </header>
      {children}
    </main>
  );
}
