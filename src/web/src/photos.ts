import { computed, reactive, ref, shallowRef } from 'vue';
import { ApiError, request } from './api';
import { session, signedOut } from './session';
import { newestFirst, uploads } from './uploads';

export interface Photo {
  id: string;
  name: string;
  video: boolean;
  uploadedAt: string;
  /** Only while it is in the upload list */
  file?: File;
}

interface Page {
  photos: Photo[];
  total: number;
  next?: number;
}

const loaded = shallowRef<Photo[]>([]);
const total = ref(0);
/** Error code if they could not be loaded */
export const photosProblem = ref<string>();
/** The photo shown full screen */
export const viewer = reactive({ id: undefined as string | undefined });

const queued = computed(() =>
  newestFirst.value.flatMap(({ photo, file }) => (photo ? [{ ...photo, file, name: file.name } as Photo] : [])),
);
/** Earlier uploads, without those that the upload list shows already. */
export const earlier = computed(() => {
  const ids = new Set(queued.value.map((photo) => photo.id));
  return loaded.value.filter((photo) => !ids.has(photo.id));
});
/** How many photos this device has uploaded, including those since the last answer of the server. */
export const photoCount = computed(() => {
  const known = new Set(loaded.value.map((photo) => photo.id));
  return total.value + uploads.filter(({ state, photo }) => state === 'created' && photo && !known.has(photo.id)).length;
});
/** Everything to browse through in the viewer. */
export const allPhotos = computed(() => [...queued.value, ...earlier.value]);

let next: number | undefined;
let loading: Promise<void> | undefined;
let generation = 0;

export function resetPhotos() {
  generation++;
  loading = undefined;
  next = undefined;
  photosProblem.value = undefined;
  total.value = 0;
  loaded.value = [];
  viewer.id = undefined;
}

export function reloadPhotos() {
  generation++;
  loading = undefined;
  next = undefined;
  return load();
}

export async function loadMore() {
  if (next !== undefined) await load(next);
}

function load(before?: number): Promise<void> {
  if (!session.current.canView) return Promise.resolve();
  const current = generation;
  loading ??= request<Page>('GET', before === undefined ? '/api/photos' : `/api/photos?before=${before}`)
    .then((page) => {
      if (current !== generation) return;
      photosProblem.value = undefined;
      next = page.next;
      total.value = page.total;
      loaded.value = before === undefined ? page.photos : [...loaded.value, ...page.photos];
    })
    .catch((error: unknown) => {
      // Anything else is tried again when scrolling further or opening the page the next time.
      if (current !== generation) return;
      if (error instanceof ApiError && error.status === 401) signedOut();
      else photosProblem.value = error instanceof ApiError ? error.code : 'other';
    })
    .finally(() => {
      if (current === generation) loading = undefined;
    });
  return loading;
}
