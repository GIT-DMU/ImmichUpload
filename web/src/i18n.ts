const en = {
  yourName: 'Your name',
  password: 'Password',
  showPassword: 'Show password',
  signIn: 'Sign in',
  signInOnce: 'You only need to sign in once on this device.',
  signOut: 'Sign out',
  confirmSignOut: 'Sign out on this device? You will need the password to sign in again.',
  greeting: 'Hi {name}, your photos and videos go into this album.',
  choose: 'Choose photos',
  dropHint: 'or drop them here',
  installTitle: 'Save as an app',
  installIos: 'Tap {share} Share and then “Add to Home Screen”. You may have to sign in once more in the app.',
  installAndroid: 'Then you find it next to your other apps, and in your gallery under “Share”.',
  install: 'Install',
  close: 'Close',
  uploading: 'Uploading {done} of {total}',
  offline: 'No internet connection. The upload continues on its own.',
  keepOpen: 'Please keep this page open.',
  finished: { one: '1 file uploaded', other: '{count} files uploaded' },
  nothingNew: 'Everything is already in the album',
  duplicates: { one: '1 was already in the album.', other: '{count} were already in the album.' },
  failures: { one: '1 file failed.', other: '{count} files failed.' },
  retry: 'Try again',
  retryAll: 'Try again',
  clear: 'Clear list',
  yourUploads: 'Your uploads',
  photoCount: { one: '1 file from this device', other: '{count} files from this device' },
  openPhoto: 'Open {name}',
  sharedTitle: { one: 'Add 1 shared file?', other: 'Add {count} shared files?' },
  sharedText: 'Sent here from the share menu of this device.',
  sharedAdd: 'Add',
  sharedDiscard: 'Discard',
  uploadedOn: 'Uploaded on {date}',
  previous: 'Previous',
  next: 'Next',
  previewMissing: 'There is no preview. It may still be in the making, or the file was deleted.',
  errors: {
    wrong_password: 'Wrong password.',
    name_missing: 'Please enter your name.',
    too_many_attempts: 'Too many attempts. Please try again in {minutes} minutes.',
    immich_unreachable: 'The photo server is not available right now.',
    immich_denied: 'The photo server refuses access. The API key or its permissions need checking.',
    immich_rejected: 'The photo server did not accept this file or album.',
    too_large: 'File is too large',
    unsupported: 'File type is not supported',
    storage_full: 'The server is full',
    unreadable: 'File cannot be read. Please choose it again.',
    network: 'No connection to the server.',
    other: 'Something went wrong.',
  },
};

const de: typeof en = {
  yourName: 'Dein Name',
  password: 'Passwort',
  showPassword: 'Passwort anzeigen',
  signIn: 'Anmelden',
  signInOnce: 'Du musst dich auf diesem Gerät nur einmal anmelden.',
  signOut: 'Abmelden',
  confirmSignOut: 'Auf diesem Gerät abmelden? Zum erneuten Anmelden brauchst du wieder das Passwort.',
  greeting: 'Hallo {name}, deine Fotos und Videos landen in diesem Album.',
  choose: 'Fotos auswählen',
  dropHint: 'oder hierher ziehen',
  installTitle: 'Als App speichern',
  installIos:
    'Tippe auf {share} Teilen und dann auf „Zum Home-Bildschirm“. In der App musst du dich eventuell noch einmal anmelden.',
  installAndroid: 'Du findest sie dann bei deinen Apps und in der Galerie unter „Teilen“.',
  install: 'Installieren',
  close: 'Schließen',
  uploading: '{done} von {total} hochgeladen',
  offline: 'Keine Internetverbindung. Es geht von selbst weiter.',
  keepOpen: 'Bitte lass diese Seite geöffnet.',
  finished: { one: '1 Datei hochgeladen', other: '{count} Dateien hochgeladen' },
  nothingNew: 'Alles ist schon im Album',
  duplicates: { one: '1 war schon im Album.', other: '{count} waren schon im Album.' },
  failures: { one: '1 Datei hat nicht geklappt.', other: '{count} Dateien haben nicht geklappt.' },
  retry: 'Nochmal versuchen',
  retryAll: 'Nochmal versuchen',
  clear: 'Liste leeren',
  yourUploads: 'Deine Uploads',
  photoCount: { one: '1 Datei von diesem Gerät', other: '{count} Dateien von diesem Gerät' },
  openPhoto: '{name} öffnen',
  sharedTitle: { one: '1 geteilte Datei hinzufügen?', other: '{count} geteilte Dateien hinzufügen?' },
  sharedText: 'Über das Teilen-Menü dieses Geräts gesendet.',
  sharedAdd: 'Hinzufügen',
  sharedDiscard: 'Verwerfen',
  uploadedOn: 'Hochgeladen am {date}',
  previous: 'Zurück',
  next: 'Weiter',
  previewMissing: 'Keine Vorschau vorhanden. Sie wird vielleicht noch erstellt oder die Datei wurde gelöscht.',
  errors: {
    wrong_password: 'Das Passwort stimmt nicht.',
    name_missing: 'Bitte gib deinen Namen ein.',
    too_many_attempts: 'Zu viele Versuche. Bitte probiere es in {minutes} Minuten noch einmal.',
    immich_unreachable: 'Der Fotoserver ist gerade nicht erreichbar.',
    immich_denied: 'Der Fotoserver verweigert den Zugriff. API-Key und Berechtigungen müssen geprüft werden.',
    immich_rejected: 'Der Fotoserver hat die Datei oder das Album nicht akzeptiert.',
    too_large: 'Datei ist zu groß',
    unsupported: 'Dateityp wird nicht unterstützt',
    storage_full: 'Der Server ist voll',
    unreadable: 'Datei ist nicht lesbar. Bitte wähle sie neu aus.',
    network: 'Keine Verbindung zum Server.',
    other: 'Etwas ist schiefgelaufen.',
  },
};

type Texts = typeof en;
type ErrorCode = keyof Texts['errors'];
type Key = Exclude<keyof Texts, 'errors'>;
type Values = Record<string, string | number | undefined>;

const german = navigator.language.toLowerCase().startsWith('de');
const texts = german ? de : en;
export const language = german ? 'de' : 'en';
document.documentElement.lang = language;

const fill = (text: string, values: Values) =>
  text.replace(/\{(\w+)\}/g, (match, name: string) => String(values[name] ?? match));

/** Text for a key, with {placeholders} filled in. A count picks singular or plural. */
export function t(key: Key, values: Values = {}): string {
  const text = texts[key];
  return fill(typeof text === 'string' ? text : values.count === 1 ? text.one : text.other, values);
}

/** Text for an error code of the server. */
export function errorText(code: string | undefined, values: Values = {}): string {
  return fill(texts.errors[code as ErrorCode] ?? texts.errors.other, values);
}
