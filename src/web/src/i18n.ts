import en from '../locales/en.json';

type Texts = typeof en;
type ErrorCode = keyof Texts['errors'];
type Key = Exclude<keyof Texts, 'errors'>;
type Values = Record<string, string | number | undefined>;

// Every file in the folder is a language. A test makes sure that all of them are complete.
const locales = import.meta.glob<Texts>('../locales/*.json', { eager: true, import: 'default' });

/** The server puts the configured language into the page. */
export const language = document.documentElement.lang;
const texts = locales[`../locales/${language}.json`] ?? en;
const plurals = new Intl.PluralRules(language);

const fill = (text: string, values: Values) =>
  text.replace(/\{(\w+)\}/g, (match, name: string) => String(values[name] ?? match));

/** Text for a key, with {placeholders} filled in. A count picks the plural form, such as "one" or "other". */
export function t(key: Key, values: Values = {}): string {
  const text: string | ({ other: string } & Partial<Record<Intl.LDMLPluralRule, string>>) = texts[key];
  if (typeof text === 'string') return fill(text, values);
  return fill(text[plurals.select(Number(values.count))] ?? text.other, values);
}

/** Text for an error code of the server. */
export function errorText(code: string | undefined, values: Values = {}): string {
  return fill(texts.errors[code as ErrorCode] ?? texts.errors.other, values);
}
