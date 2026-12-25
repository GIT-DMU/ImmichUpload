<script setup lang="ts">
import { onBeforeUnmount, ref, useTemplateRef } from 'vue';
import { t } from '../i18n';
import type { Photo } from '../photos';

const { photo } = defineProps<{ photo: Photo }>();
const preview = `/api/photos/${photo.id}/preview`;
const source = ref(preview);
const missing = ref(false);
const video = useTemplateRef('video');
let objectUrl: string | undefined;

function imageFailed() {
  if (objectUrl || !photo.file) {
    missing.value = true;
    return;
  }
  // Just uploaded and Immich has no preview yet, but the file itself is still at hand.
  objectUrl = URL.createObjectURL(photo.file);
  source.value = objectUrl;
}

onBeforeUnmount(() => {
  if (objectUrl) URL.revokeObjectURL(objectUrl);
  // Without this, a removed video keeps downloading.
  video.value?.pause();
  video.value?.removeAttribute('src');
  video.value?.load();
});
</script>

<template>
  <p v-if="missing">{{ t('previewMissing') }}</p>
  <video
    v-else-if="photo.video"
    ref="video"
    :src="`/api/photos/${photo.id}/video`"
    :poster="preview"
    controls
    playsinline
    preload="metadata"
    @error="missing = true"
  ></video>
  <img v-else :src="source" :alt="photo.name" draggable="false" @error="imageFailed" />
</template>
