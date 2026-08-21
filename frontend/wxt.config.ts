import { defineConfig } from 'wxt';

export default defineConfig({
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Browser Extension',
    description: 'A WXT and React browser extension.',
    permissions: ['storage'],
    action: {
      default_title: 'Browser Extension',
      default_popup: 'popup.html',
    },
  },
});
