import { useEffect } from 'preact/hooks';

import { changePreferences, getPreferences } from '../api/preferences';
import { lang, storeLang } from '../i18n';
import type { Lang } from '../i18n';

/** Saves l as the panel's language and reloads the page in it. */
export async function switchLang(l: Lang): Promise<void> {
  await changePreferences({ language: l });
  storeLang(l);
  location.reload();
}

/** At the first setup the browser's language becomes the panel's, so its messages speak it too. */
export function rememberLang(): void {
  changePreferences({ language: lang() }).catch(() => {
    // the setting stays empty: the messages stay Ukrainian until the user picks a language
  });
}

/**
 * After login, follows the language saved on the server when this browser shows another one. The reload
 * happens only when the browser keeps the choice; otherwise it would load in the old language again.
 */
export function useServerLang(): void {
  useEffect(() => {
    getPreferences()
      .then((p) => {
        if (p.language !== null && p.language !== lang() && storeLang(p.language)) {
          location.reload();
        }
      })
      .catch(() => {
        // the browser's language stays: nothing else depends on it
      });
  }, []);
}
