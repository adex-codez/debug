import { defineConfig } from 'wxt';

const apiOrigin = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env?.VITE_API_ORIGIN ?? 'http://localhost:8080';
const apiHostPermission = `${apiOrigin.replace(/\/$/, '')}/*`;

export default defineConfig({
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Browser Extension',
    description: 'A WXT and React browser extension.',
    permissions: ['storage', 'tabs'],
    host_permissions: [apiHostPermission],
    action: {
      default_title: 'Browser Extension',
      default_popup: 'popup.html',
    },
  },
});
