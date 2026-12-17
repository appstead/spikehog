import type { ComponentChildren } from 'preact';

export const routers = ['tplink', 'asus', 'keenetic', 'mikrotik', 'other'] as const;
export type Router = (typeof routers)[number];

export const routerNames: Readonly<Record<Router, string>> = {
  tplink: 'TP-Link',
  asus: 'ASUS',
  keenetic: 'Keenetic',
  mikrotik: 'MikroTik',
  other: 'Інший',
};

export const systems = ['android', 'iphone', 'windows', 'macos'] as const;
export type DeviceSystem = (typeof systems)[number];

export const systemNames: Readonly<Record<DeviceSystem, string>> = {
  android: 'Android',
  iphone: 'iPhone',
  windows: 'Windows',
  macos: 'macOS',
};

const arrow = ' → ';

function Path({ parts }: { readonly parts: readonly string[] }) {
  return (
    <>
      {parts.map((p, i) => (
        <span key={p}>
          {i > 0 && arrow}
          <b>{p}</b>
        </span>
      ))}
    </>
  );
}

/** The steps to make the router hand out spikehog's address as the network's DNS server. */
export function routerSteps(router: Router, ip: string): readonly ComponentChildren[] {
  const primary = (field: string) => (
    <>
      У полі «{field}» вкажіть <b>{ip}</b>.
    </>
  );
  const save = 'Збережіть. Телефони підхоплять зміни після перепідключення до Wi-Fi.';

  switch (router) {
    case 'tplink':
      return [
        <>
          Відкрийте <b>tplinkwifi.net</b> і увійдіть як адміністратор.
        </>,
        <>
          Перейдіть: <Path parts={['Додатково', 'Мережа', 'DHCP-сервер']} />.
        </>,
        primary('Основний DNS'),
        <>
          Поле «Додатковий DNS» залиште <b>порожнім</b>.
        </>,
        save,
      ];
    case 'asus':
      return [
        <>
          Відкрийте <b>router.asus.com</b> і увійдіть як адміністратор.
        </>,
        <>
          Перейдіть: <Path parts={['Локальна мережа', 'DHCP-сервер']} />.
        </>,
        primary('DNS-сервер 1'),
        <>
          «DNS-сервер 2» залиште порожнім, а «Повідомляти IP роутера разом із DNS» — <b>Ні</b>.
        </>,
        save,
      ];
    case 'keenetic':
      return [
        <>
          Відкрийте <b>my.keenetic.net</b> і увійдіть як адміністратор.
        </>,
        <>
          Перейдіть: <Path parts={['Мої мережі і Wi-Fi', 'Домашня мережа']} /> і відкрийте налаштування DHCP-сервера.
        </>,
        primary('DNS 1'),
        <>
          «DNS 2» залиште <b>порожнім</b>.
        </>,
        save,
      ];
    case 'mikrotik':
      return [
        <>
          Відкрийте WinBox або WebFig роутера.
        </>,
        <>
          Перейдіть: <Path parts={['IP', 'DHCP Server', 'Networks']} /> і відкрийте вашу мережу.
        </>,
        primary('DNS Servers'),
        <>
          Інших адрес у «DNS Servers» не залишайте.
        </>,
        <>Натисніть OK. Пристрої підхоплять зміни, коли поновлять адресу (або після перепідключення).</>,
      ];
    case 'other':
      return [
        <>
          Відкрийте сторінку роутера — зазвичай <b>192.168.0.1</b> або <b>192.168.1.1</b> (адреса є на наліпці знизу).
        </>,
        <>Знайдіть розділ «LAN», «Локальна мережа» або «DHCP-сервер».</>,
        <>
          У полі «Основний DNS» або «DNS 1» вкажіть <b>{ip}</b>.
        </>,
        <>Друге поле DNS залиште порожнім.</>,
        save,
      ];
  }
}

/** The steps to point one device at spikehog, for when the router cannot be changed. */
export function deviceSteps(system: DeviceSystem, ip: string): readonly ComponentChildren[] {
  switch (system) {
    case 'android':
      return [
        <>
          Відкрийте <Path parts={['Налаштування', 'Мережа та інтернет', 'Wi-Fi']} /> і натисніть ⚙ біля своєї мережі.
        </>,
        <>
          Натисніть «Змінити», відкрийте «Додаткові параметри» і в «Параметрах IP» виберіть <b>Статичні</b>.
        </>,
        <>
          У полі «DNS 1» вкажіть <b>{ip}</b>, «DNS 2» залиште порожнім.
        </>,
        <>
          Якщо в «Приватному DNS» вказано адресу сервера — поставте <b>Автоматично</b>, інакше телефон обходитиме
          spikehog.
        </>,
      ];
    case 'iphone':
      return [
        <>
          Відкрийте <Path parts={['Параметри', 'Wi-Fi']} /> і натисніть ⓘ біля своєї мережі.
        </>,
        <>
          Натисніть «Налаштувати DNS» і виберіть <b>Вручну</b>.
        </>,
        <>
          Видаліть наявні сервери й додайте <b>{ip}</b>. Збережіть.
        </>,
      ];
    case 'windows':
      return [
        <>
          Відкрийте <Path parts={['Параметри', 'Мережа й Інтернет']} /> і виберіть своє з’єднання (Wi-Fi або Ethernet).
        </>,
        <>
          Біля «Призначення DNS-сервера» натисніть «Змінити» і виберіть <b>Вручну</b>, увімкніть IPv4.
        </>,
        <>
          У полі «Бажаний DNS» вкажіть <b>{ip}</b>, «Додатковий DNS» залиште порожнім. Збережіть.
        </>,
      ];
    case 'macos':
      return [
        <>
          Відкрийте <Path parts={['Системні параметри', 'Мережа']} />, виберіть Wi-Fi і натисніть «Подробиці».
        </>,
        <>
          На вкладці <b>DNS</b> видаліть наявні сервери кнопкою «−».
        </>,
        <>
          Додайте <b>{ip}</b> кнопкою «+» і натисніть OK.
        </>,
      ];
  }
}
