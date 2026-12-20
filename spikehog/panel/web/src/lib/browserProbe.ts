/** spikehog answers every name under it locally (rulefile.BrowserCheckDomain in the Go code). */
export const browserCheckDomain = 'spikehog-check.internal';

/** A random label for one probe: 16 lower-case hex digits, the form the panel accepts. */
export function newProbeToken(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(8));

  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

/**
 * Makes the browser look up the probe name, the way it looks up any site: with its own DNS-over-HTTPS or
 * iCloud Private Relay that lookup never reaches spikehog. The image itself never loads.
 */
export function sendProbe(token: string): void {
  const img = new Image();
  img.src = `http://${token}.${browserCheckDomain}/probe.png`;
}
