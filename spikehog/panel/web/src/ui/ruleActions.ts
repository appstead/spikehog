import { ApiError } from '../api/client';
import { removeRule, setRule } from '../api/rules';
import type { RuleAction, RuleChange } from '../api/rules';
import { t } from '../i18n';
import type { Key } from '../i18n';
import { durationWords } from '../lib/format';
import { errorText } from './errors';
import { showToast } from './toast';

/** What the user sees after a rule change: whether it is live, and how long devices may lag. */
export function changeText(change: RuleChange, effect: RuleAction): string {
  if (!change.applied) {
    return t('rule.pending');
  }
  const lag = change.devicesMayCacheSec;
  if (effect === 'block') {
    return lag === null ? t('rule.blocked') : t('rule.blockedLag', { duration: durationWords(lag) });
  }

  return lag === null ? t('rule.allowed') : t('rule.allowedLag', { duration: durationWords(lag) });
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
        label: t('rule.undo'),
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

const ruleProblems: Partial<Readonly<Record<ApiError['code'], Key>>> = {
  bad_domain: 'rule.badDomain',
  too_broad: 'rule.tooBroad',
  too_many_rules: 'rule.tooMany',
  read_only_rule: 'rule.readOnly',
};

/** The text for a failed rule change: rule-specific problems first, then the general ones. */
export function ruleErrorText(err: unknown): string {
  const key = err instanceof ApiError ? ruleProblems[err.code] : undefined;

  return key === undefined ? errorText(err) : t(key);
}
