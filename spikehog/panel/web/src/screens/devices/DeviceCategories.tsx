import { useState } from 'preact/hooks';

import { categories, updateDevice } from '../../api/devices';
import type { Category, Device } from '../../api/devices';
import { t } from '../../i18n';
import { groupTitle } from '../../lib/groups';
import { deviceTitle } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { showToast } from '../../ui/toast';

/** The categories a kids device has blocked besides its profile: one toggle each, saved at once. */
export function DeviceCategories({ device: d, onSaved }: { readonly device: Device; readonly onSaved: () => void }) {
  const [busy, setBusy] = useState(false);
  const title = deviceTitle(d);

  const toggle = async (c: Category) => {
    const on = !d.categories.includes(c);
    const next = categories.filter((x) => (x === c ? on : d.categories.includes(x)));
    setBusy(true);
    try {
      const res = await updateDevice(d.id, { categories: next });
      const done = t(on ? 'categories.blocked' : 'categories.allowed', { name: title, group: groupTitle(c).toLowerCase() });
      showToast({ tone: 'success', text: res.restarting ? `${done} ${t('categories.restart')}` : done });
      onSaved();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    }
    setBusy(false);
  };

  return (
    <div class="device-categories" role="group" aria-label={t('categories.groupFor', { name: title, ip: d.ip })}>
      <span class="device-categories-label">{t('categories.label')}</span>
      {categories.map((c) => {
        const on = d.categories.includes(c);

        return (
          <button
            key={c}
            type="button"
            class={on ? 'day-toggle day-toggle-on' : 'day-toggle'}
            aria-pressed={on}
            disabled={busy}
            onClick={() => void toggle(c)}
          >
            {groupTitle(c)}
          </button>
        );
      })}
    </div>
  );
}
