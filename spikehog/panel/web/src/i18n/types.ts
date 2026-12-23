/** A text whose form follows a count (params.count): Intl.PluralRules picks the form, other is the fallback. */
export type PluralMessage = Readonly<Partial<Record<Intl.LDMLPluralRule, string>>> & { readonly other: string };

export type Message = string | PluralMessage;

export type Catalog = Readonly<Record<string, Message>>;
