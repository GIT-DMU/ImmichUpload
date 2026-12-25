/**
 * The key pair that proves that this is the device that signed in. The browser does not hand out the
 * private key, not even to this page, so it cannot be copied along with the cookies.
 */
const ALGORITHM = { name: 'ECDSA', namedCurve: 'P-256' };

/** Browsers only offer cryptography over HTTPS (and on localhost). */
export const canHaveKey = Boolean(globalThis.crypto?.subtle);

const finished = <T>(request: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });

async function withStore<T>(mode: IDBTransactionMode, use: (store: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const opening = indexedDB.open('device', 1);
  opening.onupgradeneeded = () => opening.result.createObjectStore('keys');
  const database = await finished(opening);
  try {
    return await finished(use(database.transaction('keys', mode).objectStore('keys')));
  } finally {
    database.close();
  }
}

const encode = (data: ArrayBuffer) => btoa(String.fromCharCode(...new Uint8Array(data)));

/** Creates a new key for this device and returns the public part. */
export async function createKey(): Promise<string> {
  const { privateKey, publicKey } = await crypto.subtle.generateKey(ALGORITHM, false, ['sign', 'verify']);
  await withStore('readwrite', (store) => store.put(privateKey, 'private'));
  return encode(await crypto.subtle.exportKey('spki', publicKey));
}

/** Signs a text, or returns nothing if this device has no key (any more). */
export async function sign(text: string): Promise<string | undefined> {
  if (!canHaveKey) return;
  const key = await withStore<CryptoKey | undefined>('readonly', (store) => store.get('private'));
  if (!key) return;
  return encode(await crypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, key, new TextEncoder().encode(text)));
}
