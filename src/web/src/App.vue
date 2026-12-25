<script setup lang="ts">
import { onMounted, watch } from 'vue';
import LoginForm from './components/LoginForm.vue';
import PhotoViewer from './components/PhotoViewer.vue';
import UploadPage from './components/UploadPage.vue';
import { reloadPhotos, resetPhotos, viewer } from './photos';
import { newVersion, update } from './api';
import { loadSession, session } from './session';
import { loadSharedFiles } from './shared';
import { resume, uploads } from './uploads';

let timer: number | undefined;

async function start() {
  clearTimeout(timer);
  if (!(await loadSession())) {
    // Opened without a connection. Try again until there is one.
    timer = window.setTimeout(start, 5000);
    return;
  }
  if (!session.current.signedIn) return;
  resume();
  reloadPhotos();
  await loadSharedFiles();
  // Immich may only be restarting.
  if (session.current.problem) timer = window.setTimeout(start, 30_000);
}

watch(
  () => session.view,
  (view) => view === 'login' && resetPhotos(),
);
// Updates an open page as soon as nothing gets lost.
watch(
  () => newVersion.value && !viewer.id && uploads.every(({ state }) => state === 'created' || state === 'duplicate'),
  (ready) => ready && update(),
);
onMounted(start);
</script>

<template>
  <LoginForm v-if="session.view === 'login'" @signed-in="start" />
  <UploadPage v-else-if="session.view === 'main'" />
  <PhotoViewer v-if="viewer.id" />
</template>
