import type { QueryEntry } from '../api/queries';
import { t } from '../i18n';
import type { Key } from '../i18n';

/** config.yml's list group for phishing and malware feeds; the panel calls its blocks threats. */
export const threatsGroup = 'threats';

const groupTitles: Readonly<Record<string, Key>> = {
  ads: 'group.ads',
  threats: 'group.threats',
  mine: 'group.mine',
  adult: 'group.adult',
  doh: 'group.doh',
  bypass: 'group.doh',
  schedule: 'group.schedule',
  pause: 'group.pause',
  quarantine: 'group.quarantine',
  iot: 'group.iot',
  nrd: 'group.nrd',
  social: 'group.social',
  gaming: 'group.gaming',
  gambling: 'group.gambling',
  video: 'group.video',
};

/** The name of a list group; a group the user added keeps its own name. */
export function groupTitle(name: string): string {
  const key = groupTitles[name];

  return key === undefined ? name : t(key);
}

const groupDescriptions: Readonly<Record<string, Key>> = {
  ads: 'groupText.ads',
  threats: 'groupText.threats',
  mine: 'groupText.mine',
  adult: 'groupText.adult',
  social: 'groupText.social',
  gaming: 'groupText.gaming',
  gambling: 'groupText.gambling',
  video: 'groupText.video',
  nrd: 'groupText.nrd',
  doh: 'groupText.doh',
};

export function groupDescription(name: string): string | null {
  const key = groupDescriptions[name];

  return key === undefined ? null : t(key);
}

/** Why a query got its answer, as the journal shows it. */
export type Outcome =
  | { readonly kind: 'allowed' }
  | { readonly kind: 'cached' }
  | { readonly kind: 'safesearch' }
  | { readonly kind: 'threat' }
  | { readonly kind: 'blocked'; readonly group: string | null };

export function outcome(e: QueryEntry): Outcome {
  if (e.status === 'blocked') {
    if (e.blockedBy.some((m) => m.list === threatsGroup)) {
      return { kind: 'threat' };
    }

    return { kind: 'blocked', group: e.blockedBy[0]?.list ?? null };
  }
  if (e.reason.startsWith('SAFESEARCH')) {
    return { kind: 'safesearch' };
  }

  return e.responseType === 'CACHED' ? { kind: 'cached' } : { kind: 'allowed' };
}

const shortGroup: Readonly<Record<string, Key>> = {
  ads: 'groupShort.ads',
  mine: 'groupShort.mine',
  adult: 'groupShort.adult',
  doh: 'groupShort.doh',
  bypass: 'groupShort.doh',
  schedule: 'groupShort.schedule',
  pause: 'groupShort.pause',
  quarantine: 'groupShort.quarantine',
  iot: 'groupShort.iot',
  nrd: 'groupShort.nrd',
  social: 'groupShort.social',
  gaming: 'groupShort.gaming',
  gambling: 'groupShort.gambling',
  video: 'groupShort.video',
};

function shortGroupName(group: string): string {
  const key = shortGroup[group];

  return key === undefined ? group : t(key);
}

export function outcomeLabel(o: Outcome): string {
  switch (o.kind) {
    case 'allowed':
      return t('outcome.allowed');
    case 'cached':
      return t('outcome.cached');
    case 'safesearch':
      return t('outcome.safesearch');
    case 'threat':
      return t('outcome.threat');
    case 'blocked':
      return o.group === null ? t('outcome.blocked') : t('outcome.blockedBy', { group: shortGroupName(o.group) });
  }
}
