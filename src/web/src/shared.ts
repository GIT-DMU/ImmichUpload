import { ref, shallowRef } from 'vue';
import { addFiles } from './uploads';

const CACHE = 'shared-files';

/**
 * Files that the Android share sheet handed over, stored by the service worker. Another website could
 * send some as well, so they are only uploaded after the user agreed.
 */
export const sharedFiles = shallowRef<File[]>([]);

export const shareFailed = ref(false);

export async function loadSharedFiles() {
  try {
    if (location.search === '?shared=failed') shareFailed.value = true;
    await readSharedFiles();
  } catch (error) {
    console.error(error);
    shareFailed.value = true;
  }
}

async function readSharedFiles() {
  if (!('caches' in window)) return;
  if (location.search) history.replaceState(null, '', '/');
  const cache = await caches.open(CACHE);
  const files: File[] = [];
  for (const key of await cache.keys()) {
    const response = await cache.match(key);
    if (!response) continue;
    const name = decodeURIComponent(response.headers.get('x-file-name') ?? '');
    const type = response.headers.get('content-type') ?? '';
    const lastModified = Number(response.headers.get('x-last-modified'));
    files.push(new File([await response.blob()], name, { type, lastModified }));
  }
  sharedFiles.value = files;
}

export async function decideSharedFiles(accept: boolean) {
  if (accept) addFiles(sharedFiles.value);
  sharedFiles.value = [];
  await forgetSharedFiles();
}

export async function forgetSharedFiles() {
  if ('caches' in window) await caches.delete(CACHE);
}
