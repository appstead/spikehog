import type { QueryEntry } from '../api/queries';

/** config.yml's list group for phishing and malware feeds; the panel calls its blocks threats. */
export const threatsGroup = 'threats';

const groupTitles: Readonly<Record<string, string>> = {
  ads: 'Реклама і трекери',
  threats: 'Загрози',
  mine: 'Ваш список у config',
  adult: 'Вміст 18+',
  doh: 'Обхід DNS',
  bypass: 'Обхід DNS',
  schedule: 'За розкладом',
  quarantine: 'Карантин',
  iot: 'Поза списком IoT',
  nrd: 'Нові домени',
  social: 'Соцмережі',
  gaming: 'Ігри',
  gambling: 'Азартні ігри',
  video: 'Відео',
};

/** The Ukrainian name of a list group; a group the user added keeps its own name. */
export function groupTitle(name: string): string {
  return groupTitles[name] ?? name;
}

const groupDescriptions: Readonly<Record<string, string>> = {
  ads: 'Реклама, трекери, метрики й телеметрія. Рідко ламає сайти.',
  threats: 'Фішинг, шкідливе ПЗ, шахрайство, криптоджекінг.',
  mine: 'Домени з config/denylist.txt на сервері.',
  adult: 'Сайти для дорослих — лише на пристроях з дитячим профілем.',
  social: 'Facebook, Instagram, TikTok, X, Snapchat та інші соцмережі — для дитячих пристроїв, яким це ввімкнено.',
  gaming: 'Ігрові крамниці, онлайн-ігри й ігри в браузері — для дитячих пристроїв, яким це ввімкнено.',
  gambling: 'Казино, ставки й лотереї — для дитячих пристроїв, яким це ввімкнено.',
  video: 'YouTube, Twitch, Netflix та інші відеосервіси — для дитячих пристроїв, яким це ввімкнено.',
  nrd: 'Домени, зареєстровані за останній тиждень: на них часто запускають фішинг, ще до того, як вони потраплять у списки загроз. Вмикається в налаштуваннях.',
  doh: 'Сервери зашифрованого DNS, через які пристрій міг би обійти spikehog. Дитячі пристрої — завжди, інші — якщо це ввімкнено в налаштуваннях.',
};

export function groupDescription(name: string): string | null {
  return groupDescriptions[name] ?? null;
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

const shortGroup: Readonly<Record<string, string>> = {
  ads: 'Реклама',
  mine: 'Ваш список',
  adult: '18+',
  doh: 'обхід DNS',
  bypass: 'обхід DNS',
  schedule: 'розклад',
  quarantine: 'карантин',
  iot: 'поза списком IoT',
  nrd: 'новий домен',
  social: 'соцмережі',
  gaming: 'ігри',
  gambling: 'азартні ігри',
  video: 'відео',
};

export function outcomeLabel(o: Outcome): string {
  switch (o.kind) {
    case 'allowed':
      return 'Дозволено';
    case 'cached':
      return 'З кешу';
    case 'safesearch':
      return 'Безпечний пошук';
    case 'threat':
      return 'Загроза';
    case 'blocked':
      return o.group === null ? 'Заблоковано' : `Заблоковано · ${shortGroup[o.group] ?? o.group}`;
  }
}
