<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, useTemplateRef } from 'vue';
import { dayLabel } from '../dates';
import { t } from '../i18n';
import { earlier, loadMore, total, type Photo } from '../photos';
import PhotoTile from './PhotoTile.vue';

const days = computed(() => {
  const groups: { label: string; photos: Photo[] }[] = [];
  for (const photo of earlier.value) {
    const label = dayLabel(photo.uploadedAt);
    const last = groups.at(-1);
    if (last?.label === label) last.photos.push(photo);
    else groups.push({ label, photos: [photo] });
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
        <p id="gallery-count">{{ t('photoCount', { count: total }) }}</p>
      </div>
    </div>
    <template v-for="day in days" :key="day.label">
      <h3 class="day">{{ day.label }}</h3>
      <ul class="grid">
        <PhotoTile v-for="photo in day.photos" :key="photo.id" :photo="photo" />
      </ul>
    </template>
  </section>
  <div ref="end"></div>
</template>
