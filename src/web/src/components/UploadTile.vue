<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef } from 'vue';
import { errorText, t } from '../i18n';
import { viewer } from '../photos';
import { session } from '../session';
import { drawThumbnail } from '../thumbnails';
import { canRetry, retry, type Upload } from '../uploads';
import AppIcon from './AppIcon.vue';
import HeartButton from './HeartButton.vue';
import ProgressRing from './ProgressRing.vue';
import ServerThumbnail from './ServerThumbnail.vue';

const { item } = defineProps<{ item: Upload }>();
const canvas = useTemplateRef('canvas');
const drawn = ref(false);
const isImage = item.file.type.startsWith('image/');
const isVideo = item.file.type.startsWith('video/');
const inProgress = computed(() => item.state === 'waiting' || item.state === 'active');
const problem = computed(() => errorText(item.error));

onMounted(async () => {
  if (isImage) drawn.value = await drawThumbnail(item.file, () => canvas.value);
});
</script>

<template>
  <li class="tile" :class="{ video: item.photo?.video }" :data-state="item.state" :title="item.file.name">
    <canvas v-show="drawn" ref="canvas"></canvas>
    <!-- For videos and formats that the browser cannot draw itself -->
    <ServerThumbnail v-if="!drawn && item.photo && session.current.canView" :id="item.photo.id" />
    <AppIcon v-if="!drawn && item.state !== 'failed'" :name="isVideo ? 'video' : 'image'" />
    <ProgressRing v-if="inProgress" :percent="(item.sent / item.file.size) * 100" />
    <span class="badge"><AppIcon name="check" /></span>
    <button
      v-if="item.photo && session.current.canView"
      type="button"
      class="open"
      :aria-label="t('openPhoto', { name: item.file.name })"
      @click="viewer.id = item.photo.id"
    ></button>
    <HeartButton v-if="item.photo && session.current.canView" :id="item.photo.id" :name="item.file.name" />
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
