<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { t } from '../i18n';
import { reloadPhotos } from '../photos';
import { canRetry, retry, uploading, uploads, type Upload } from '../uploads';
import UploadTile from './UploadTile.vue';

const online = ref(navigator.onLine);
const count = (state: Upload['state']) => uploads.filter((item) => item.state === state).length;

const progress = computed(() => {
  const total = uploads.reduce((sum, item) => sum + item.file.size, 0);
  const sent = uploads.reduce((sum, item) => sum + (item.state === 'failed' ? item.file.size : item.sent), 0);
  return total ? (sent / total) * 100 : 0;
});
const title = computed(() => {
  const created = count('created');
  if (uploading.value) return t('uploading', { done: created + count('duplicate'), total: uploads.length });
  return created === 0 && count('failed') === 0 ? t('nothingNew') : t('finished', { count: created });
});
const notes = computed(() => {
  const list = [];
  const duplicates = count('duplicate');
  const failed = count('failed');
  if (uploading.value) list.push(online.value ? t('keepOpen') : t('offline'));
  else if (duplicates > 0 && duplicates < uploads.length) list.push(t('duplicates', { count: duplicates }));
  if (failed > 0) list.push(t('failures', { count: failed }));
  return list.join(' ');
});

function clear() {
  uploads.splice(0);
  reloadPhotos();
}

/* Keep the screen on while uploading, phones pause pages when they lock */

let wakeLock: Promise<WakeLockSentinel | undefined> | undefined;
async function updateWakeLock() {
  if (!navigator.wakeLock) return;
  if (uploading.value && !wakeLock && document.visibilityState === 'visible') {
    wakeLock = navigator.wakeLock.request('screen').catch(() => undefined);
    (await wakeLock)?.addEventListener('release', () => (wakeLock = undefined));
  } else if (!uploading.value && wakeLock) {
    const lock = await wakeLock;
    wakeLock = undefined;
    await lock?.release();
  }
}
watch(uploading, updateWakeLock, { immediate: true });

const listeners = new AbortController();
onMounted(() => {
  const { signal } = listeners;
  addEventListener('online', () => (online.value = true), { signal });
  addEventListener('offline', () => (online.value = false), { signal });
  addEventListener('beforeunload', (event) => uploading.value && event.preventDefault(), { signal });
  document.addEventListener('visibilitychange', updateWakeLock, { signal });
});
onBeforeUnmount(() => listeners.abort());
</script>

<template>
  <section v-if="uploads.length > 0" id="queue">
    <div class="summary">
      <div>
        <h2 id="summary-title" aria-live="polite">{{ title }}</h2>
        <p id="summary-text">{{ notes }}</p>
      </div>
      <button
        v-if="!uploading && uploads.some(canRetry)"
        type="button"
        class="button small secondary"
        @click="retry(uploads.filter(canRetry))"
      >
        {{ t('retry') }}
      </button>
      <button v-if="!uploading" id="clear" type="button" class="button small secondary" @click="clear">
        {{ t('clear') }}
      </button>
    </div>
    <div v-if="uploading" class="bar"><div :style="{ width: `${progress}%` }"></div></div>
    <ul id="grid" class="grid">
      <UploadTile v-for="item in uploads" :key="item.key" :item="item" />
    </ul>
  </section>
</template>
