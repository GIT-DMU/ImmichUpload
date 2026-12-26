import { computed, reactive, ref, shallowRef } from 'vue';
import { ApiError, request } from './api';
import { favorites, rememberFavorite, resetFavorites } from './favorites';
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
  photos: (Photo & { favorite: boolean })[];
  total: number;
  next?: number;
}

/** Photos from the server, which come in pages. */
function photoList(filter: Record<string, string>) {
  const loaded = shallowRef<Photo[]>([]);
  const total = ref(0);
  /** Error code if they could not be loaded */
  const problem = ref<string>();
  /** To tell "none" from "not known yet" */
  const known = ref(false);
  let next: number | undefined;
  let loading: Promise<void> | undefined;
  let generation = 0;

  function load(before?: number): Promise<void> {
    if (!session.current.canView) return Promise.resolve();
    const current = generation;
    const query = new URLSearchParams(before === undefined ? filter : { ...filter, before: String(before) });
    loading ??= request<Page>('GET', `/api/photos?${query}`)
      .then((page) => {
        if (current !== generation) return;
        for (const { id, favorite } of page.photos) rememberFavorite(id, favorite);
        problem.value = undefined;
        known.value = true;
        next = page.next;
        total.value = page.total;
        loaded.value = before === undefined ? page.photos : [...loaded.value, ...page.photos];
      })
      .catch((error: unknown) => {
        // Anything else is tried again when scrolling further or opening the page the next time.
        if (current !== generation) return;
        if (error instanceof ApiError && error.status === 401) signedOut();
        else problem.value = error instanceof ApiError ? error.code : 'other';
      })
      .finally(() => {
        if (current === generation) loading = undefined;
      });
    return loading;
  }

  function startOver() {
    generation++;
    loading = undefined;
    next = undefined;
  }

  return {
    loaded,
    total,
    problem,
    known,
    reload() {
      startOver();
      return load();
    },
    async loadMore() {
      if (next !== undefined) await load(next);
    },
    reset() {
      startOver();
      problem.value = undefined;
      known.value = false;
      total.value = 0;
      loaded.value = [];
    },
  };
}

const everything = photoList({});
const liked = photoList({ favorites: 'true' });

export const tab = ref<'all' | 'favorites'>('all');
const list = computed(() => (tab.value === 'all' ? everything : liked));
export const photosProblem = computed(() => list.value.problem.value);
export const listKnown = computed(() => list.value.known.value);
/** The photo shown full screen */
export const viewer = reactive({ id: undefined as string | undefined });

const queued = computed(() =>
  newestFirst.value.flatMap(({ photo, file }) => (photo ? [{ ...photo, file, name: file.name } as Photo] : [])),
);
/** What the server knows and the upload list does not show already. */
export const listed = computed(() => {
  const files = new Map(queued.value.map(({ id, file }) => [id, file]));
  if (tab.value === 'all') return everything.loaded.value.filter((photo) => !files.has(photo.id));
  // The open one stays until the viewer has moved on, even without its heart.
  return liked.loaded.value
    .filter(({ id }) => favorites.has(id) || id === viewer.id)
    .map((photo) => ({ ...photo, file: files.get(photo.id) }));
});
/** How many photos this device has uploaded, including those since the last answer of the server. */
export const photoCount = computed(() => {
  const known = new Set(everything.loaded.value.map((photo) => photo.id));
  const added = uploads.filter(({ state, photo }) => state === 'created' && photo && !known.has(photo.id));
  return everything.total.value + added.length;
});
export const favoriteCount = computed(
  () => liked.total.value - liked.loaded.value.filter(({ id }) => !favorites.has(id)).length,
);
/** Everything to browse through in the viewer. */
export const allPhotos = computed(() => (tab.value === 'all' ? [...queued.value, ...listed.value] : listed.value));

export function openTab(name: typeof tab.value) {
  if (tab.value === name) return;
  tab.value = name;
  if (name === 'favorites') liked.reload();
}

export function resetPhotos() {
  tab.value = 'all';
  viewer.id = undefined;
  everything.reset();
  liked.reset();
  resetFavorites();
}

export async function reloadPhotos() {
  await Promise.all([everything.reload(), tab.value === 'favorites' && liked.reload()]);
}

export const loadMore = () => list.value.loadMore();
