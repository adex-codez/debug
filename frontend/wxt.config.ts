import { defineConfig } from 'wxt';

const apiOrigin = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env?.VITE_API_ORIGIN ?? 'http://localhost:8080';
const apiHostPermission = `${apiOrigin.replace(/\/$/, '')}/*`;

export default defineConfig({
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Debug',
    description: 'Capture screenshots and record page interactions for an AI agent to diagnose and solve browser issues.',
    permissions: ['storage', 'tabs', 'activeTab'],
    host_permissions: [apiHostPermission],
    web_accessible_resources: [
      {
        resources: ['oauth-callback.html'],
        matches: ['<all_urls>'],
      },
    ],
    action: {
      default_title: 'Debug',
      default_popup: 'popup.html',
    },
    icons: {
      16: 'icon-16.png',
      32: 'icon-32.png',
      48: 'icon-48.png',
      128: 'icon-128.png',
    },
  },
});
