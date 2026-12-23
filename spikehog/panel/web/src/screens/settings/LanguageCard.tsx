import { ChevronDown } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { lang, langs, t } from '../../i18n';
import type { Lang } from '../../i18n';
import { switchLang } from '../../lib/language';
import { errorText } from '../../ui/errors';
import { SettingRow } from '../../ui/SettingRow';
import { showToast } from '../../ui/toast';

/** Each language by its own name, so someone who cannot read the current one still finds theirs. */
const names: Readonly<Record<Lang, string>> = { uk: 'Українська', en: 'English' };

/** Settings → language: the panel's, its notifications' and the weekly report's. */
export function LanguageCard() {
  const [busy, setBusy] = useState(false);

  const pick = async (l: Lang) => {
    setBusy(true);
    try {
      await switchLang(l);
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
      setBusy(false);
    }
  };

  return (
    <section class="card panel-card" aria-labelledby="language-title">
      <div class="card-head">
        <h2 id="language-title">{t('language.title')}</h2>
      </div>
      <SettingRow title={t('language.choose')} text={t('language.text')}>
        <label class="select">
          <span class="sr-only">{t('language.choose')}</span>
          <select
            value={lang()}
            disabled={busy}
            onChange={(e) => {
              const v = e.currentTarget.value;
              const next = langs.find((l) => l === v);
              if (next !== undefined && next !== lang()) {
                void pick(next);
              }
            }}
          >
            {langs.map((l) => (
              <option key={l} value={l} lang={l}>
                {names[l]}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
      </SettingRow>
    </section>
  );
}
