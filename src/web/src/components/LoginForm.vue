<script setup lang="ts">
import { ref, watch } from 'vue';
import { ApiError, send, update } from '../api';
import { canHaveKey, createKey } from '../device';
import { errorText, t } from '../i18n';
import { session } from '../session';
import AppIcon from './AppIcon.vue';

const emit = defineEmits<{ signedIn: [] }>();
const title = document.title;
const name = ref('');
const password = ref('');
const visible = ref(false);
const busy = ref(false);
const error = ref(canHaveKey ? '' : errorText('https_needed'));

watch(
  () => session.current.name,
  (known) => (name.value ||= known ?? ''),
  { immediate: true },
);

async function signIn() {
  busy.value = true;
  error.value = '';
  try {
    const { publicKey, keep } = await createKey().catch(() => {
      throw new ApiError(400, { error: canHaveKey ? 'no_storage' : 'https_needed' });
    });
    await send('POST', '/api/login', { json: { name: name.value, password: password.value, publicKey } });
    await keep();
    emit('signedIn');
  } catch (failure) {
    // An outdated page may no longer be able to sign in.
    if (failure instanceof ApiError && failure.code === 'invalid_request' && update()) return;
    error.value = failure instanceof ApiError ? errorText(failure.code, failure.details) : errorText(undefined);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <section id="login" class="auth">
    <form class="card" @submit.prevent="signIn">
      <img class="auth-logo" src="/icons/icon.svg" alt="" />
      <h1>{{ title }}</h1>
      <p v-if="error" id="login-error" class="alert" role="alert">{{ error }}</p>
      <p v-if="session.current.passwordChanged" id="password-changed" class="notice">{{ t('passwordChanged') }}</p>
      <p v-else-if="session.current.confirmDevice" id="confirm-device" class="notice">{{ t('confirmDevice') }}</p>
      <label for="name">{{ t('yourName') }}</label>
      <input id="name" v-model="name" name="name" autocomplete="given-name" maxlength="40" required />
      <label for="password">{{ t(session.current.passwordChanged ? 'newPassword' : 'password') }}</label>
      <div class="password">
        <input
          id="password"
          v-model="password"
          name="password"
          :type="visible ? 'text' : 'password'"
          autocomplete="current-password"
          required
        />
        <button
          type="button"
          class="icon-button"
          :aria-label="t('showPassword')"
          :title="t('showPassword')"
          :aria-pressed="visible"
          @click="visible = !visible"
        >
          <AppIcon name="eye" />
        </button>
      </div>
      <button class="button" type="submit" :disabled="busy">{{ t('signIn') }}</button>
      <p class="hint">{{ t('signInOnce') }}</p>
    </form>
  </section>
</template>
