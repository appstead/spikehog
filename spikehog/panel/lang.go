package panel

// lang is the language of the texts the panel sends itself (notifications, the weekly report, Telegram's
// answers): preferences.json's. An install from before the setting has none, and stays Ukrainian.
func (o *Ops) lang() string {
	p, err := o.prefs.Get()
	if err != nil {
		o.log.Warn("Ops.lang: the preferences cannot be read", "error", err)

		return LangUK
	}

	if p.Language == "" {
		return LangUK
	}

	return p.Language
}

// tr picks the text for lang: English for LangEN, Ukrainian for anything else. The UI's own texts live in
// web/src/i18n.
func tr(lang, uk, en string) string {
	if lang == LangEN {
		return en
	}

	return uk
}
