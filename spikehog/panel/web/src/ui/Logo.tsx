export type LogoMarkProps = { readonly size: number };

/** The hedgehog mark from the design file (logo/mark). */
export function LogoMark({ size }: LogoMarkProps) {
  return (
    <svg class="logo-mark" width={size} height={size} viewBox="0 0 40 40" aria-hidden="true">
      <rect width="40" height="40" rx="11" fill="var(--color-brand-primary)" />
      <path
        fill="#fff"
        d="M6.5 29.5 8.2 24.2 4.8 22.6 9.2 20.2 7.4 16.2 12.2 16.6 12.6 11.8 16.6 14.2 18.6 9.6 21.6 13.2 24.8 10.2 25.8 14.6 29.4 13.6 28.9 17.2C31.6 18.2 33.6 20.4 34.8 23.2L35.6 24.6C36 25.4 35.6 26.3 34.7 26.5L31.6 27.2 30.6 29.5Z"
      />
      <circle cx="29.4" cy="21.2" r="1.35" fill="var(--color-brand-primary)" />
      <circle cx="34.6" cy="25.2" r=".95" fill="var(--color-brand-primary)" />
    </svg>
  );
}

export function Logo() {
  return (
    <span class="logo">
      <LogoMark size={32} />
      <span class="logo-word">spikehog</span>
    </span>
  );
}
