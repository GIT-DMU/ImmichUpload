<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, useTemplateRef, watch } from 'vue';
import { dayLabel } from '../dates';
import { favoriteProblem } from '../favorites';
import { errorText, t } from '../i18n';
import {
  favoriteCount,
  listed,
  listKnown,
  loadMore,
  openTab,
  photoCount,
  photosProblem,
  reloadPhotos,
  tab,
  type Photo,
} from '../photos';
import { newestFirst, uploads, type Upload } from '../uploads';
import AppIcon from './AppIcon.vue';
import PhotoTile from './PhotoTile.vue';
import UploadTile from './UploadTile.vue';

const days = computed(() => {
  const groups: { label: string; uploads: Upload[]; photos: Photo[] }[] = [];
  // Files show up right away, in the place where they belong once they are uploaded.
  const added = tab.value === 'all' ? newestFirst.value : [];
  if (added.length > 0) groups.push({ label: dayLabel(new Date().toISOString()), uploads: added, photos: [] });
  for (const photo of listed.value) {
    const label = dayLabel(photo.uploadedAt);
    const last = groups.at(-1);
    if (last?.label === label) last.photos.push(photo);
    else groups.push({ label, uploads: [], photos: [photo] });
  }
  return groups;
});

const end = useTemplateRef('end');
const observer = new IntersectionObserver((entries) => entries.some((entry) => entry.isIntersecting) && loadMore(), {
  rootMargin: '600px',
});
onMounted(() => end.value && observer.observe(end.value));
// The observer only reports changes. If the end is still in sight after loading, there is room for more.
watch(
  days,
  () => {
    if (!end.value) return;
    observer.unobserve(end.value);
    observer.observe(end.value);
  },
  { flush: 'post' },
);
// Whoever adds files wants to see them.
watch(
  () => uploads.length,
  (count, before) => count > before && openTab('all'),
);
onBeforeUnmount(() => observer.disconnect());
</script>

<template>
  <section v-if="days.length > 0 || tab === 'favorites'" id="gallery">
    <div class="summary">
      <div>
        <h2>{{ t('yourUploads') }}</h2>
        <p v-if="photoCount > 0" id="gallery-count">{{ t('photoCount', { count: photoCount }) }}</p>
      </div>
      <div v-if="photoCount > 0" id="tabs" role="group" :aria-label="t('yourUploads')">
        <button type="button" :aria-pressed="tab === 'all'" @click="openTab('all')">{{ t('all') }}</button>
        <button id="tab-favorites" type="button" :aria-pressed="tab === 'favorites'" @click="openTab('favorites')">
          <AppIcon name="heart" />{{ t('favorites') }}
          <span v-if="tab === 'favorites' && favoriteCount > 0">{{ favoriteCount }}</span>
        </button>
      </div>
    </div>
    <p v-if="favoriteProblem" id="favorite-problem" class="alert" role="alert">
      {{ t('favoriteNotSaved') }} {{ errorText(favoriteProblem) }}
    </p>
    <p v-if="tab === 'favorites' && days.length === 0 && listKnown" id="no-favorites" class="hint">
      {{ t('noFavorites') }}
    </p>
    <template v-for="day in days" :key="day.label">
      <h3 class="day">{{ day.label }}</h3>
      <ul class="grid">
        <UploadTile v-for="item in day.uploads" :key="item.key" :item="item" />
        <PhotoTile v-for="photo in day.photos" :key="photo.id" :photo="photo" />
      </ul>
    </template>
  </section>
  <div v-if="photosProblem" id="gallery-problem" class="alert" role="alert">
    <p>{{ t('uploadsMissing') }} {{ errorText(photosProblem) }}</p>
    <button type="button" class="button small secondary" @click="reloadPhotos">{{ t('retry') }}</button>
  </div>
  <div ref="end"></div>
</template>
