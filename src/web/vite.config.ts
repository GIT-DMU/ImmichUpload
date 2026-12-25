import vue from '@vitejs/plugin-vue';
import { defineConfig } from 'vite';

export default defineConfig({
  plugins: [
    vue(),
    // The Go server fills this in. Only for "npm run dev":
    { name: 'dev-language', apply: 'serve', transformIndexHtml: (html) => html.replace('{{language}}', process.env.APP_LANGUAGE ?? 'en') },
  ],
  // The content security policy does not allow inlined scripts and fonts.
  build: { assetsInlineLimit: 0, modulePreload: { polyfill: false } },
  // "npm run dev" expects the Go server on port 8080.
  server: { proxy: { '/api': 'http://127.0.0.1:8080' } },
});
