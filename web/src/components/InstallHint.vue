<script lang="ts">
import { ref } from 'vue';

interface InstallPrompt extends Event {
  prompt(): Promise<void>;
}

// Chrome sends this once and possibly before the page is shown, so it is caught here.
const installPrompt = ref<InstallPrompt>();
const closed = ref(localStorage.getItem('installHintClosed') !== null);
addEventListener('beforeinstallprompt', (event) => {
  event.preventDefault();
  installPrompt.value = event as InstallPrompt;
});
addEventListener('appinstalled', () => (closed.value = true));
</script>

<script setup lang="ts">
import { t } from '../i18n';
import AppIcon from './AppIcon.vue';

const installed =
  matchMedia('(display-mode: standalone)').matches || Boolean((navigator as { standalone?: boolean }).standalone);
const ios =
  /iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
const [beforeIcon, afterIcon] = t('installIos').split('{share}');

function close() {
  localStorage.setItem('installHintClosed', '1');
  closed.value = true;
}
</script>

<template>
  <div v-if="!installed && !closed && (ios || installPrompt)" class="notice">
    <AppIcon name="phone" />
    <div>
      <strong>{{ t('installTitle') }}</strong>
      <p v-if="ios">{{ beforeIcon }}<AppIcon name="share" />{{ afterIcon }}</p>
      <p v-else>{{ t('installAndroid') }}</p>
    </div>
    <button v-if="!ios" type="button" class="button small" @click="installPrompt?.prompt()">{{ t('install') }}</button>
    <button type="button" class="icon-button" :aria-label="t('close')" :title="t('close')" @click="close">
      <AppIcon name="close" />
    </button>
  </div>
</template>
