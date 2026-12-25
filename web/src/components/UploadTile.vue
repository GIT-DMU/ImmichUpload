<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef } from 'vue';
import { errorText, t } from '../i18n';
import { viewer } from '../photos';
import { session } from '../session';
import { drawThumbnail } from '../thumbnails';
import { canRetry, retry, type Upload } from '../uploads';
import AppIcon from './AppIcon.vue';

const { item } = defineProps<{ item: Upload }>();
const canvas = useTemplateRef('canvas');
const drawn = ref(false);
const isImage = item.file.type.startsWith('image/');
const isVideo = item.file.type.startsWith('video/');
const problem = computed(() => errorText(item.error));

onMounted(async () => {
  if (isImage) drawn.value = await drawThumbnail(item.file, () => canvas.value);
});
</script>

<template>
  <li class="tile" :data-state="item.state" :title="item.file.name">
    <canvas v-show="drawn" ref="canvas"></canvas>
    <AppIcon v-if="!drawn && item.state !== 'failed'" :name="isVideo ? 'video' : 'image'" />
    <div v-if="item.state === 'active'" class="bar">
      <div :style="{ width: `${(item.sent / item.file.size) * 100}%` }"></div>
    </div>
    <span class="badge"><AppIcon name="check" /></span>
    <button
      v-if="item.photo && session.current.canView"
      type="button"
      class="open"
      :aria-label="t('openPhoto', { name: item.file.name })"
      @click="viewer.id = item.photo.id"
    ></button>
    <button
      v-if="item.state === 'failed'"
      type="button"
      class="failure"
      :disabled="!canRetry(item)"
      :aria-label="canRetry(item) ? `${item.file.name}: ${problem} ${t('retry')}` : undefined"
      @click="retry([item])"
    >
      <AppIcon :name="canRetry(item) ? 'retry' : 'alert'" />{{ problem }}
    </button>
  </li>
</template>
