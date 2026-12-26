<script setup lang="ts">
import { computed } from 'vue';
import { favorites, toggleFavorite } from '../favorites';
import { t } from '../i18n';
import AppIcon from './AppIcon.vue';

const { id } = defineProps<{ id: string; name: string }>();
const favorite = computed(() => favorites.has(id));
</script>

<template>
  <button
    type="button"
    class="heart"
    :aria-pressed="favorite"
    :aria-label="t('favorite', { name })"
    :title="t(favorite ? 'removeFavorite' : 'addFavorite')"
    @click="toggleFavorite(id)"
  >
    <AppIcon name="heart" />
  </button>
</template>
