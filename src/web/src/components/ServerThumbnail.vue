<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue';

const { id } = defineProps<{ id: string }>();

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
  <img
    :src="`/api/photos/${id}/thumbnail${attempt ? `?retry=${attempt}` : ''}`"
    :class="{ loaded }"
    alt=""
    loading="lazy"
    @load="loaded = true"
    @error="tryAgain"
  />
</template>
