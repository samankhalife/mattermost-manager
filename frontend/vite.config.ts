import { defineConfig, loadEnv } from 'vite';
import vue from '@vitejs/plugin-vue';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '..', '');
  const apiTarget = env.VITE_API_PROXY_TARGET || 'http://127.0.0.1:8081';

  return {
    base: '/',
    plugins: [vue()],
    server: {
      port: 5173,
      strictPort: true,
      proxy: { '/api': { target: apiTarget, changeOrigin: false, ws: true } },
    },
    build: {
      outDir: 'dist',
      sourcemap: true,
      rollupOptions: {
        output: {
          manualChunks: {
            vue: ['vue', 'vue-router', 'pinia'],
            primevue: ['primevue/config', 'primevue/datatable', 'primevue/column', 'primevue/inputtext', 'primevue/paginator', 'primevue/select', '@primeuix/themes/aura'],
          },
        },
      },
    },
  };
});
