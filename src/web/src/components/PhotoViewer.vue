<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue';
import { dateAndTime } from '../dates';
import { t } from '../i18n';
import { allPhotos, loadMore, viewer } from '../photos';
import AppIcon from './AppIcon.vue';
import HeartButton from './HeartButton.vue';
import ViewerMedia from './ViewerMedia.vue';

const SWIPE_DISTANCE = 50;
const dialog = useTemplateRef('dialog');
const index = computed(() => allPhotos.value.findIndex((photo) => photo.id === viewer.id));
const photo = computed(() => allPhotos.value[index.value]);
const previous = computed(() => allPhotos.value[index.value - 1]);
const next = computed(() => allPhotos.value[index.value + 1]);

function show(target: typeof photo.value) {
  if (target) viewer.id = target.id;
}

watch(
  index,
  (position) => {
    if (position + 3 >= allPhotos.value.length) loadMore();
    for (const neighbour of [next.value, previous.value]) {
      if (neighbour && !neighbour.video) new Image().src = `/api/photos/${neighbour.id}/preview`;
    }
  },
  { immediate: true },
);

/* The back button of the phone closes the photo instead of leaving the app. */

const close = () => (viewer.id = undefined);
const zoomed = ref(false);
const updateZoom = () => (zoomed.value = (window.visualViewport?.scale ?? 1) > 1.05);
onMounted(() => {
  dialog.value?.showModal();
  history.pushState({ viewer: true }, '');
  addEventListener('popstate', close);
  window.visualViewport?.addEventListener('resize', updateZoom);
});
onBeforeUnmount(() => {
  removeEventListener('popstate', close);
  window.visualViewport?.removeEventListener('resize', updateZoom);
  if (history.state?.viewer) history.back();
});

function onKey(event: KeyboardEvent) {
  if (event.target instanceof HTMLVideoElement) return;
  if (event.key === 'ArrowLeft') show(previous.value);
  if (event.key === 'ArrowRight') show(next.value);
}

/* Swiping. While zoomed in, one finger moves the photo as usual. */

let startX: number | undefined;
const moved = ref(0);
function onDown(event: PointerEvent) {
  startX = event.isPrimary && event.pointerType !== 'mouse' && !zoomed.value ? event.clientX : undefined;
}
function onMove(event: PointerEvent) {
  if (startX !== undefined && event.isPrimary) moved.value = event.clientX - startX;
}
function onUp(event: PointerEvent) {
  if (startX === undefined || !event.isPrimary) return;
  const distance = event.clientX - startX;
  cancelSwipe();
  if (Math.abs(distance) >= SWIPE_DISTANCE) show(distance < 0 ? next.value : previous.value);
}
function cancelSwipe() {
  startX = undefined;
  moved.value = 0;
}
</script>

<template>
  <dialog id="viewer" ref="dialog" :class="{ zoomed }" aria-labelledby="viewer-name" @close="close" @keydown="onKey">
    <div class="viewer-bar">
      <button
        id="viewer-close"
        type="button"
        class="icon-button"
        :aria-label="t('close')"
        :title="t('close')"
        @click="close"
      >
        <AppIcon name="close" />
      </button>
      <div>
        <strong id="viewer-name">{{ photo?.name }}</strong>
        <span v-if="photo" id="viewer-date">{{ t('uploadedOn', { date: dateAndTime(photo.uploadedAt) }) }}</span>
      </div>
      <HeartButton v-if="photo" :id="photo.id" class="icon-button" :name="photo.name" />
    </div>
    <div
      id="viewer-stage"
      :style="{ transform: moved ? `translateX(${moved}px)` : undefined }"
      @pointerdown="onDown"
      @pointermove="onMove"
      @pointerup="onUp"
      @pointercancel="cancelSwipe"
    >
      <ViewerMedia v-if="photo" :key="photo.id" :photo="photo" />
    </div>
    <button
      v-show="previous"
      id="viewer-previous"
      type="button"
      class="icon-button"
      :aria-label="t('previous')"
      :title="t('previous')"
      @click="show(previous)"
    >
      <AppIcon name="previous" />
    </button>
    <button
      v-show="next"
      id="viewer-next"
      type="button"
      class="icon-button"
      :aria-label="t('next')"
      :title="t('next')"
      @click="show(next)"
    >
      <AppIcon name="next" />
    </button>
  </dialog>
</template>
