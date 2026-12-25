<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue';
import { t } from '../i18n';
import { viewer, type Photo } from '../photos';
import AppIcon from './AppIcon.vue';

const { photo } = defineProps<{ photo: Photo }>();

// Immich creates thumbnails in the background, a fresh photo may not have one yet.
const retryAfter = [2000, 5000, 15_000, 60_000];
const attempt = ref(0);
const loaded = ref(false);
let timer: number | undefined;

function tryAgain() {
  const delay = retryAfter[attempt.value];
  if (delay) timer = window.setTimeout(() => attempt.value++, delay);
}
onBeforeUnmount(() => clearTimeout(timer));
</script>

<template>
  <li class="tile" :class="{ video: photo.video }">
    <img
      :src="`/api/photos/${photo.id}/thumbnail${attempt ? `?retry=${attempt}` : ''}`"
      :class="{ loaded }"
      alt=""
      loading="lazy"
      @load="loaded = true"
      @error="tryAgain"
    />
    <AppIcon :name="photo.video ? 'video' : 'image'" />
    <button
      type="button"
      class="open"
      :aria-label="t('openPhoto', { name: photo.name })"
      @click="viewer.id = photo.id"
    ></button>
  </li>
</template>
