import { createContext } from 'preact';
import { useContext } from 'preact/hooks';

/** Where the panel runs, as /api/session names it: the Docker image, or a native install (macOS, Linux). */
export type Platform = 'docker' | 'macos' | 'linux';

export const platforms: readonly Platform[] = ['docker', 'macos', 'linux'];

/** Shell commands for spikehog's maintenance; they must match the installers' names and paths. */
export interface Commands {
  readonly setupCode: string;
  readonly resetPassword: string;
  readonly restart: string;
  /** Turns "HTTPS only" off when HTTPS stopped working. */
  readonly allowHTTP: string;
  /** Installs the latest release, where the panel cannot (the image, or an install without spikehog-update). */
  readonly update: string;
}

// one installer for every platform: on macOS it hands over to macos/install.sh, and it keeps config and data
const installer = 'curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh';

// Native installs: the panel's files belong to the service account, so its commands run as that user, not as root.
const macPanel = 'sudo -u _spikehog /opt/spikehog/bin/spikehog-panel';
const linuxPanel = 'sudo -u spikehog /opt/spikehog/bin/spikehog-panel';

export function commandsFor(platform: Platform): Commands {
  switch (platform) {
    case 'docker':
      return {
        setupCode: 'docker exec spikehog-panel /app/spikehog-panel setup-code',
        resetPassword: 'docker compose exec panel /app/spikehog-panel reset-password',
        restart: 'docker compose restart',
        allowHTTP: 'docker exec spikehog-panel /app/spikehog-panel allow-http',
        update: installer,
      };
    case 'macos':
      return {
        setupCode: `${macPanel} setup-code`,
        resetPassword: `${macPanel} reset-password`,
        restart: 'sudo launchctl kickstart -k system/io.github.appstead.spikehog.dns',
        allowHTTP: `${macPanel} allow-http`,
        update: installer,
      };
    case 'linux':
      return {
        setupCode: `${linuxPanel} setup-code`,
        resetPassword: `${linuxPanel} reset-password`,
        restart: 'sudo systemctl restart spikehog-dns',
        allowHTTP: `${linuxPanel} allow-http`,
        update: installer,
      };
  }
}

export const PlatformContext = createContext<Platform>('docker');

/** The commands for the platform the panel runs on. */
export function useCommands(): Commands {
  return commandsFor(useContext(PlatformContext));
}
