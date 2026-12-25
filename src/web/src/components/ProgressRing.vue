<script setup lang="ts">
/** Fills up while a file is sent. Once everything is sent it turns until Immich has the file. */
defineProps<{ percent: number }>();
</script>

<template>
  <svg class="ring" :class="{ turning: percent >= 100 }" viewBox="0 0 48 48" aria-hidden="true">
    <circle class="track" cx="24" cy="24" r="19" />
    <circle
      v-if="percent > 0"
      class="value"
      cx="24"
      cy="24"
      r="19"
      pathLength="100"
      :stroke-dasharray="`${percent >= 100 ? 25 : percent} 100`"
    />
  </svg>
</template>
