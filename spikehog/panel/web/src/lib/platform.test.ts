import { describe, expect, it } from 'vitest';

import { commandsFor, platforms } from './platform';

describe('commandsFor', () => {
  it('runs a native Linux install\'s panel commands as its service account, and restarts it with systemd', () => {
    expect(commandsFor('linux')).toEqual({
      setupCode: 'sudo -u spikehog /opt/spikehog/bin/spikehog-panel setup-code',
      resetPassword: 'sudo -u spikehog /opt/spikehog/bin/spikehog-panel reset-password',
      restart: 'sudo systemctl restart spikehog-dns',
      allowHTTP: 'sudo -u spikehog /opt/spikehog/bin/spikehog-panel allow-http',
      update: 'curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh',
    });
  });

  it('never shows one platform\'s commands on another', () => {
    const setupCodes = platforms.map((p) => commandsFor(p).setupCode);
    expect(new Set(setupCodes).size).toBe(platforms.length);
  });
});
