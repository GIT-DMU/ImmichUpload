import { reactive, ref } from 'vue';
import { ApiError, request } from './api';
import { signedOut } from './session';

/** IDs of the photos with a heart, as far as they are known here */
export const favorites = reactive(new Set<string>());
/** Error code if the last heart could not be saved */
export const favoriteProblem = ref<string>();
const saving = new Set<string>();

function show(id: string, favorite: boolean) {
  if (favorite) favorites.add(id);
  else favorites.delete(id);
}

/** Takes over what the server says, unless there is a newer change on its way. */
export function rememberFavorite(id: string, favorite: boolean) {
  if (!saving.has(id)) show(id, favorite);
}

export function resetFavorites() {
  favorites.clear();
  favoriteProblem.value = undefined;
}

/** Shows the change right away. Tapping again while it is being saved counts as well. */
export async function toggleFavorite(id: string) {
  let saved = favorites.has(id);
  show(id, !saved);
  if (saving.has(id)) return;
  saving.add(id);
  try {
    while (favorites.has(id) !== saved) {
      await request(saved ? 'DELETE' : 'PUT', `/api/photos/${id}/favorite`);
      saved = !saved;
    }
    favoriteProblem.value = undefined;
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      signedOut();
    } else {
      show(id, saved);
      favoriteProblem.value = error instanceof ApiError ? error.code : 'other';
    }
  } finally {
    saving.delete(id);
  }
}
