<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, useTemplateRef } from 'vue';
import { dayLabel } from '../dates';
import { errorText, t } from '../i18n';
import { earlier, loadMore, photoCount, photosProblem, reloadPhotos, type Photo } from '../photos';
import { newestFirst, type Upload } from '../uploads';
import PhotoTile from './PhotoTile.vue';
import UploadTile from './UploadTile.vue';

const days = computed(() => {
  const groups: { label: string; uploads: Upload[]; photos: Photo[] }[] = [];
  // Files show up right away, in the place where they belong once they are uploaded.
  const uploads = newestFirst.value;
  if (uploads.length > 0) groups.push({ label: dayLabel(new Date().toISOString()), uploads, photos: [] });
  for (const photo of earlier.value) {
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
onBeforeUnmount(() => observer.disconnect());
</script>

<template>
  <section v-if="days.length > 0" id="gallery">
    <div class="summary">
      <div>
        <h2>{{ t('yourUploads') }}</h2>
        <p v-if="photoCount > 0" id="gallery-count">{{ t('photoCount', { count: photoCount }) }}</p>
      </div>
    </div>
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
