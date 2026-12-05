import { createApp } from 'vue';
import { createPinia } from 'pinia';
import App from './App.vue';
import router from './router';
import PrimeVue from 'primevue/config';
import ToastService from 'primevue/toastservice';
import ConfirmationService from 'primevue/confirmationservice';
import Tooltip from 'primevue/tooltip';
import Aura from '@primeuix/themes/aura';
import { applyTheme, getStoredTheme } from './theme/theme';
import 'primeicons/primeicons.css';
import './styles/index.css';
document.documentElement.lang = 'en';
document.documentElement.dir = 'ltr';
applyTheme(getStoredTheme());
createApp(App)
  .use(createPinia())
  .use(router)
  .use(ToastService)
  .use(ConfirmationService)
  .use(PrimeVue, {
    theme: {
      preset: Aura,
      options: {
        darkModeSelector: '[data-theme="dark"]',
        cssLayer: { name: 'primevue', order: 'primevue, app' },
      },
    },
    ripple: true,
  })
  .directive('tooltip', Tooltip)
  .mount('#app');
