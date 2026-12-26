<script setup lang="ts">
import { t } from '../i18n';
import { viewer, type Photo } from '../photos';
import AppIcon from './AppIcon.vue';
import HeartButton from './HeartButton.vue';
import ServerThumbnail from './ServerThumbnail.vue';

defineProps<{ photo: Photo }>();
</script>

<template>
  <li class="tile" :class="{ video: photo.video }">
    <ServerThumbnail :id="photo.id" />
    <AppIcon :name="photo.video ? 'video' : 'image'" />
    <button
      type="button"
      class="open"
      :aria-label="t('openPhoto', { name: photo.name })"
      @click="viewer.id = photo.id"
    ></button>
    <HeartButton :id="photo.id" :name="photo.name" />
  </li>
</template>
