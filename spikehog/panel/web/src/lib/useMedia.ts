import { useEffect, useState } from 'preact/hooks';

/** Phones and narrow windows get the mobile layout; the CSS breakpoint is the same 860px. */
export const narrowQuery = '(max-width: 860px)';

/** One column of cards; the same 560px as in the CSS. */
export const phoneQuery = '(max-width: 560px)';

const matches = (query: string): boolean => typeof matchMedia === 'function' && matchMedia(query).matches;

/** Whether the media query matches now, following changes (a rotated phone, a resized window). */
export function useMedia(query: string): boolean {
  const [on, setOn] = useState(() => matches(query));

  useEffect(() => {
    if (typeof matchMedia !== 'function') {
      return undefined;
    }
    const list = matchMedia(query);
    const update = () => {
      setOn(list.matches);
    };
    update();
    list.addEventListener('change', update);

    return () => {
      list.removeEventListener('change', update);
    };
  }, [query]);

  return on;
}
