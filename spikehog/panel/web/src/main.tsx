import './styles/fonts.css';
import './styles/tokens.css';
import './styles/base.css';
import './styles/screens.css';
import './styles/settings.css';

import { render } from 'preact';

import { App } from './app';
import { startLang } from './i18n';
import { applyTheme, storedTheme } from './lib/theme';

applyTheme(storedTheme());
startLang();

const root = document.getElementById('app');
if (root !== null) {
  render(<App />, root);
}
