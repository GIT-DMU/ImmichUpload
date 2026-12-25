<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';
import { ApiError, request } from '../api';
import { errorText, t } from '../i18n';
import { session } from '../session';
import { decideSharedFiles, forgetSharedFiles, sharedFiles, shareFailed } from '../shared';
import { addFiles } from '../uploads';
import AppIcon from './AppIcon.vue';
import InstallHint from './InstallHint.vue';
import PhotoGallery from './PhotoGallery.vue';
import UploadQueue from './UploadQueue.vue';
import VersionInfo from './VersionInfo.vue';

const signOutProblem = ref<string>();
async function signOut() {
  if (!confirm(t('confirmSignOut'))) return;
  try {
    await request('POST', '/api/logout');
  } catch (error) {
    // 401: somebody else has signed this device out already.
    if (!(error instanceof ApiError && error.status === 401)) {
      signOutProblem.value = error instanceof ApiError ? error.code : 'other';
      return;
    }
  }
  // The next person on this device must not get to see them.
  await forgetSharedFiles().catch(() => {});
  location.reload();
}

function choose(event: Event) {
  const input = event.target as HTMLInputElement;
  addFiles([...(input.files ?? [])]);
  input.value = '';
}

/* Dropping files anywhere on the page */

const dragDepth = ref(0);
const listeners = new AbortController();
onMounted(() => {
  const { signal } = listeners;
  const hasFiles = (event: DragEvent) => event.dataTransfer?.types.includes('Files');
  addEventListener('dragenter', (event) => hasFiles(event) && dragDepth.value++, { signal });
  addEventListener('dragleave', (event) => hasFiles(event) && dragDepth.value--, { signal });
  addEventListener('dragover', (event) => event.preventDefault(), { signal });
  addEventListener(
    'drop',
    (event) => {
      event.preventDefault();
      dragDepth.value = 0;
      if (session.current.name) addFiles(event.dataTransfer?.files ?? []);
    },
    { signal },
  );
});
onBeforeUnmount(() => listeners.abort());
</script>

<template>
  <main id="main">
    <div class="heading">
      <VersionInfo v-if="session.current.version" :version="session.current.version" />
      <h1 id="album">{{ session.current.albumName }}</h1>
      <p v-if="session.current.name">{{ t('greeting', { name: session.current.name }) }}</p>
      <button
        id="logout"
        type="button"
        class="icon-button"
        :aria-label="t('signOut')"
        :title="t('signOut')"
        @click="signOut"
      >
        <AppIcon name="logout" />
      </button>
    </div>
    <p v-if="session.current.problem" class="alert" role="alert">{{ errorText(session.current.problem) }}</p>

    <p v-if="signOutProblem" id="logout-problem" class="alert" role="alert">
      {{ t('stillSignedIn') }} {{ errorText(signOutProblem) }}
    </p>
    <p v-if="shareFailed" id="share-problem" class="alert" role="alert">{{ t('shareFailed') }}</p>

    <InstallHint />

    <div v-if="sharedFiles.length > 0" id="shared" class="notice" role="alert">
      <AppIcon name="image" />
      <div>
        <strong>{{ t('sharedTitle', { count: sharedFiles.length }) }}</strong>
        <p class="shared-names">{{ sharedFiles.map((file) => file.name).join(', ') }}</p>
        <p>{{ t('sharedText') }}</p>
        <div class="notice-buttons">
          <button id="shared-add" type="button" class="button small" @click="decideSharedFiles(true)">
            {{ t('sharedAdd') }}
          </button>
          <button id="shared-discard" type="button" class="button small secondary" @click="decideSharedFiles(false)">
            {{ t('sharedDiscard') }}
          </button>
        </div>
      </div>
    </div>

    <label v-if="session.current.name" class="drop" :class="{ over: dragDepth > 0 }">
      <input id="files" type="file" accept="image/*,video/*" multiple @change="choose" />
      <AppIcon name="upload" />
      <span class="button">{{ t('choose') }}</span>
      <span class="hint drop-hint">{{ t('dropHint') }}</span>
    </label>

    <UploadQueue />
    <PhotoGallery />
  </main>
</template>
