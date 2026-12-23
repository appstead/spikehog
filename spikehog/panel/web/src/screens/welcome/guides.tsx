import type { ComponentChildren } from 'preact';

import { t, tRich } from '../../i18n';
import type { Key } from '../../i18n';

export const routers = ['tplink', 'asus', 'keenetic', 'mikrotik', 'other'] as const;
export type Router = (typeof routers)[number];

const routerNames: Readonly<Record<Exclude<Router, 'other'>, string>> = {
  tplink: 'TP-Link',
  asus: 'ASUS',
  keenetic: 'Keenetic',
  mikrotik: 'MikroTik',
};

export function routerName(router: Router): string {
  return router === 'other' ? t('guide.otherRouter') : routerNames[router];
}

export const systems = ['android', 'iphone', 'windows', 'macos'] as const;
export type DeviceSystem = (typeof systems)[number];

export const systemNames: Readonly<Record<DeviceSystem, string>> = {
  android: 'Android',
  iphone: 'iPhone',
  windows: 'Windows',
  macos: 'macOS',
};

/** Separates the menu items of a path in the catalogs, and on screen. */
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

/** Text between ** marks in a step is what the user looks for on screen, so it is bold. */
function emphasis(text: string): ComponentChildren[] {
  return text.split('**').map((piece, i) => (i % 2 === 1 ? <b>{piece}</b> : piece));
}

/** One step: {ip} in bold, {path} as the menu path from the path key. */
function step(key: Key, ip: string, path?: Key): ComponentChildren {
  const parts = { ip: <b>{ip}</b>, ...(path === undefined ? {} : { path: <Path parts={t(path).split(arrow)} /> }) };

  return <>{tRich(key, parts).flatMap((piece) => (typeof piece === 'string' ? emphasis(piece) : [piece]))}</>;
}

/** The steps to make the router hand out spikehog's address as the network's DNS server. */
export function routerSteps(router: Router, ip: string): readonly ComponentChildren[] {
  const save = step('guide.save', ip);

  switch (router) {
    case 'tplink':
      return [
        step('guide.tplink1', ip),
        step('guide.goTo', ip, 'guide.tplinkPath'),
        step('guide.tplink3', ip),
        step('guide.tplink4', ip),
        save,
      ];
    case 'asus':
      return [step('guide.asus1', ip), step('guide.goTo', ip, 'guide.asusPath'), step('guide.asus3', ip), step('guide.asus4', ip), save];
    case 'keenetic':
      return [
        step('guide.keenetic1', ip),
        step('guide.keenetic2', ip, 'guide.keeneticPath'),
        step('guide.keenetic3', ip),
        step('guide.keenetic4', ip),
        save,
      ];
    case 'mikrotik':
      return [
        step('guide.mikrotik1', ip),
        step('guide.mikrotik2', ip, 'guide.mikrotikPath'),
        step('guide.mikrotik3', ip),
        step('guide.mikrotik4', ip),
        step('guide.mikrotik5', ip),
      ];
    case 'other':
      return [step('guide.other1', ip), step('guide.other2', ip), step('guide.other3', ip), step('guide.other4', ip), save];
  }
}

/** The steps to point one device at spikehog, for when the router cannot be changed. */
export function deviceSteps(system: DeviceSystem, ip: string): readonly ComponentChildren[] {
  switch (system) {
    case 'android':
      return [
        step('guide.android1', ip, 'guide.androidPath'),
        step('guide.android2', ip),
        step('guide.android3', ip),
        step('guide.android4', ip),
      ];
    case 'iphone':
      return [step('guide.iphone1', ip, 'guide.iphonePath'), step('guide.iphone2', ip), step('guide.iphone3', ip)];
    case 'windows':
      return [step('guide.windows1', ip, 'guide.windowsPath'), step('guide.windows2', ip), step('guide.windows3', ip)];
    case 'macos':
      return [step('guide.macos1', ip, 'guide.macosPath'), step('guide.macos2', ip), step('guide.macos3', ip)];
  }
}
