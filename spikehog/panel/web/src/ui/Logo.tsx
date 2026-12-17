export type LogoMarkProps = { readonly size: number };

/** The hedgehog mark: the 3D render on its dark tile, 128 px so it stays sharp at 2× up to 64 px. */
export function LogoMark({ size }: LogoMarkProps) {
  return <img class="logo-mark" src="/logo-mark.png" width={size} height={size} alt="" />;
}

export function Logo() {
  return (
    <span class="logo">
      <LogoMark size={32} />
      <span class="logo-word">spikehog</span>
    </span>
  );
}
