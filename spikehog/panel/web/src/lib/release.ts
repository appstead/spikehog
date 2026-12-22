import { useEffect, useState } from 'preact/hooks';

import { getSystem } from '../api/system';

// kept by the page, not by a component: an update ends every session, and the login screen replaces them all
let loadedWith: string | null = null;
let running: string | null = null;
const listeners = new Set<() => void>();

/** Notes the release the panel answers from; the first one is the release this page's scripts came with. */
export function sawRelease(version: string): void {
  loadedWith ??= version;
  if (running === version) {
    return;
  }
  running = version;
  for (const l of listeners) {
    l();
  }
}

function newRelease(): string | null {
  return running === loadedWith ? null : running;
}

/** The release the panel was updated to since this page loaded, or null while its scripts are current. */
export function useNewRelease(): string | null {
  const [version, setVersion] = useState(newRelease);

  useEffect(() => {
    const update = () => {
      setVersion(newRelease());
    };
    listeners.add(update);
    update();
    getSystem().then(
      (s) => {
        sawRelease(s.version);
      },
      () => undefined, // an extra: the next login asks again
    );

    return () => {
      listeners.delete(update);
    };
  }, []);

  return version;
}
