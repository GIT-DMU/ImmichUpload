<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue';
import { t } from '../i18n';
import AppIcon from './AppIcon.vue';

defineProps<{ version: string }>();
const open = ref(false);
const root = useTemplateRef('root');

// A tap anywhere else or Escape closes it.
const listeners = new AbortController();
onMounted(() => {
  const { signal } = listeners;
  addEventListener('pointerdown', (event) => root.value?.contains(event.target as Node) || (open.value = false), { signal });
  addEventListener('keydown', (event) => event.key === 'Escape' && (open.value = false), { signal });
});
onBeforeUnmount(() => listeners.abort());
</script>

<template>
  <div id="version" ref="root">
    <button
      type="button"
      class="icon-button"
      :aria-label="t('version')"
      :title="t('version')"
      :aria-expanded="open"
      @click="open = !open"
    >
      <AppIcon name="info" />
    </button>
    <p v-if="open" role="status">{{ t('version') }}: {{ version }}</p>
  </div>
</template>
