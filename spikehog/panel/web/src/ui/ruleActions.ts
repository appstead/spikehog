import { ApiError } from '../api/client';
import { removeRule, setRule } from '../api/rules';
import type { RuleAction, RuleChange } from '../api/rules';
import { durationWords } from '../lib/format';
import { errorText } from './errors';
import { showToast } from './toast';

/** What the user sees after a rule change: whether it is live, and how long devices may lag. */
export function changeText(change: RuleChange, effect: RuleAction): string {
  if (!change.applied) {
    return 'Збережено. Застосується, щойно spikehog відповість.';
  }
  const lag = change.devicesMayCacheSec;
  if (effect === 'block') {
    return lag === null
      ? 'Заблоковано на всіх пристроях.'
      : `Заблоковано. Пристрої, що вже відкривали сайт, можуть бачити його ще до ${durationWords(lag)} — або перепідключіть Wi-Fi.`;
  }

  return lag === null
    ? 'Розблоковано на всіх пристроях.'
    : `Розблоковано. На пристроях запрацює протягом ${durationWords(lag)}; швидше — перепідключити Wi-Fi.`;
}

/** Puts the domain back the way it was before a change. */
async function undo(domain: string, action: RuleAction, replaced: RuleAction | null): Promise<void> {
  if (replaced === null) {
    await removeRule(domain, action);
  } else {
    await setRule(domain, replaced);
  }
}

/**
 * Allows or blocks a domain for every device and reports it in a toast with an undo.
 * Resolves to true when the rule was saved; failures are reported in a toast too.
 */
export async function applyRule(domain: string, action: RuleAction, onChanged?: () => void): Promise<boolean> {
  try {
    const change = await setRule(domain, action);
    onChanged?.();
    showToast({
      tone: 'success',
      text: changeText(change, action),
      action: {
        label: 'Скасувати',
        run: () => {
          undo(domain, action, change.replaced).then(onChanged, (err: unknown) => {
            showToast({ tone: 'error', text: errorText(err) });
          });
        },
      },
    });

    return true;
  } catch (err) {
    showToast({ tone: 'error', text: ruleErrorText(err) });

    return false;
  }
}

const ruleProblems: Partial<Readonly<Record<ApiError['code'], string>>> = {
  bad_domain: 'Це не схоже на домен. Приклад: example.com або *.example.com.',
  too_broad: 'Правило надто широке — воно зачепило б увесь інтернет. Вкажіть конкретний домен.',
  too_many_rules: 'Правил забагато. Видаліть непотрібні й спробуйте ще раз.',
  read_only_rule: 'Це правило з файлу на сервері — змініть його в config.',
};

/** The text for a failed rule change: rule-specific problems first, then the general ones. */
export function ruleErrorText(err: unknown): string {
  return (err instanceof ApiError ? ruleProblems[err.code] : undefined) ?? errorText(err);
}
