import {
  Cctv, CircleHelp, Cpu, Gamepad2, Laptop, Monitor, Smartphone, Speaker, Tablet, Tv,
} from 'lucide-preact';
import type { LucideIcon } from 'lucide-preact';

import type { Device, DeviceKind } from '../api/devices';

export const kindTitles: Readonly<Record<DeviceKind, string>> = {
  phone: 'Телефон',
  tablet: 'Планшет',
  laptop: 'Ноутбук',
  desktop: 'Комп’ютер',
  tv: 'Телевізор',
  console: 'Ігрова консоль',
  speaker: 'Розумна колонка',
  camera: 'Камера',
  iot: 'Розумний пристрій',
  other: 'Інше',
};

const icons: Readonly<Record<DeviceKind, LucideIcon>> = {
  phone: Smartphone,
  tablet: Tablet,
  laptop: Laptop,
  desktop: Monitor,
  tv: Tv,
  console: Gamepad2,
  speaker: Speaker,
  camera: Cctv,
  iot: Cpu,
  other: CircleHelp,
};

export function DeviceIcon({ kind, size = 18 }: { readonly kind: DeviceKind | null; readonly size?: number }) {
  const Icon = kind === null ? CircleHelp : icons[kind];

  return (
    <span class={kind === null ? 'device-icon device-icon-unknown' : 'device-icon'} aria-hidden="true">
      <Icon size={size} />
    </span>
  );
}

/** What the network tells about a device: the name the router gave, else the brand of its MAC address. */
export function autoName(d: Pick<Device, 'hostname' | 'vendor'>): string | null {
  return d.hostname ?? (d.vendor === null ? null : `Пристрій ${d.vendor}`);
}

/** The name to show: the user's, else autoName, else a stand-in. */
export function deviceTitle(d: Pick<Device, 'name' | 'hostname' | 'vendor'>): string {
  return d.name ?? autoName(d) ?? 'Невідомий пристрій';
}
