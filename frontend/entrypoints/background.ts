import { defineBackground } from 'wxt/utils/define-background';

const apiOrigin = import.meta.env.VITE_API_ORIGIN ?? 'http://localhost:8080';
const redirectUri = browser.runtime.getURL('oauth-callback.html' as never);
const attemptLifetime = 10 * 60 * 1000;
const tokenKeys = ['accessToken', 'refreshToken', 'accessExpiresAt', 'refreshExpiresAt', 'authProvider'];

type Provider = 'google' | 'github';
type Profile = { provider: Provider; subject: string; email: string; email_verified: boolean; display_name: string; avatar_url: string };
type PublicState = { status: 'signed_in' | 'signed_out' | 'loading' | 'error'; provider?: Provider; profile?: Profile; message?: string };
type Attempt = { provider: Provider; verifier: string; tabId: number; expiresAt: number };
type AuthMessage = { type: 'auth.getState' } | { type: 'auth.getProfile' } | { type: 'auth.start'; provider: Provider } | { type: 'auth.logout' };
type ScreenshotMessage = { type: 'screenshot.capture' } | { type: 'screenshot.upload'; dataUrl: string; url: string; title: string };
type BackgroundMessage = AuthMessage | ScreenshotMessage;

let attempt: Attempt | undefined;
let state: PublicState = { status: 'signed_out' };

export default defineBackground(() => {
  browser.runtime.onMessage.addListener((message: BackgroundMessage) => handleMessage(message));
  browser.tabs.onUpdated.addListener((tabId, _changeInfo, tab) => {
    if (!attempt || attempt.tabId < 0 || tabId !== attempt.tabId || !tab.url?.startsWith(redirectUri)) return;
    void completeCallback(tab.url, attempt).finally(() => {
      attempt = undefined;
      void browser.tabs.remove(tabId).catch(() => undefined);
    });
  });
});

async function handleMessage(message: BackgroundMessage): Promise<PublicState | { dataUrl: string; url: string; title: string } | { success: boolean; error?: string } | null> {
  if (message.type === 'auth.getState') {
    state = await sessionState();
    return state;
  }
  if (message.type === 'auth.getProfile') return { status: 'signed_in', profile: await profile() };
  if (message.type === 'auth.start') return start(message.provider);
  if (message.type === 'screenshot.capture') return captureScreenshot();
  if (message.type === 'screenshot.upload') return uploadScreenshot(message.dataUrl, message.url, message.title);
  await logout();
  return state;
}

async function profile(): Promise<Profile> {
  const response = await authenticatedFetch(`${apiOrigin}/api/auth/me`);
  if (!response.ok) throw new Error('profile request failed');
  return response.json();
}

async function sessionState(): Promise<PublicState> {
  const values = await browser.storage.local.get(['accessToken', 'refreshToken', 'accessExpiresAt', 'authProvider']);
  if (typeof values.accessToken === 'string' && Number(values.accessExpiresAt) > Date.now()) return signedInState(values.authProvider);
  if (typeof values.refreshToken === 'string') {
    try { const tokens = await request('/api/auth/refresh', { refresh_token: values.refreshToken }); await browser.storage.local.set(tokens); return signedInState(values.authProvider); } catch { await browser.storage.local.remove(tokenKeys); }
  }
  return { status: 'signed_out' };
}

export async function authenticatedFetch(input: RequestInfo | URL, init: RequestInit = {}): Promise<Response> {
  const access = await browser.storage.local.get(['accessToken', 'refreshToken', 'accessExpiresAt']);
  const first = await fetchWithAccess(input, init, access.accessToken as string | undefined);
  if (first.status !== 401) return first;
  try {
    const tokens = await request('/api/auth/refresh', { refresh_token: access.refreshToken });
    await browser.storage.local.set(tokens);
    const retry = await fetchWithAccess(input, init, tokens.accessToken);
    if (retry.status !== 401) return retry;
  } catch { /* fall through to session expiry */ }
  await browser.storage.local.remove(tokenKeys);
  await notify({ status: 'signed_out', message: 'Your session expired. Sign in again.' });
  return new Response(null, { status: 401 });
}

async function fetchWithAccess(input: RequestInfo | URL, init: RequestInit, token?: string): Promise<Response> {
  const headers = new Headers(init.headers);
  if (token) headers.set('Authorization', `Bearer ${token}`);
  return fetch(input, { ...init, headers });
}

async function start(provider: Provider): Promise<PublicState> {
  if (attempt) return { status: 'error', message: 'Another sign-in is already in progress.' };
  state = { status: 'loading' };
  try {
    const verifier = randomVerifier();
    const challenge = await sha256Base64Url(verifier);
    const response = await request('/api/oauth/authorize', { provider, pkce_challenge: challenge, redirect_uri: redirectUri });
    const tab = await browser.tabs.create({ url: response.authorization_url });
    if (tab.id === undefined) throw new Error('OAuth tab did not receive an id');
    attempt = { provider, verifier, tabId: tab.id, expiresAt: Date.now() + attemptLifetime };
    return state;
  } catch {
    state = { status: 'error', message: `${providerName(provider)} sign-in is temporarily unavailable.` };
    return state;
  }
}

async function completeCallback(rawUrl: string, current: Attempt): Promise<void> {
  const callback = new URL(rawUrl);
  if (Date.now() > current.expiresAt) return notify({ status: 'error', message: 'Sign-in expired. Try again.' });
  if (callback.searchParams.get('error')) return notify({ status: 'error', message: `${providerName(current.provider)} sign-in was cancelled.` });
  try {
    const code = callback.searchParams.get('code');
    const state = callback.searchParams.get('state');
    if (!code || !state) throw new Error('OAuth callback is missing code or state');
    const tokens = await request('/api/oauth/callback', { provider: current.provider, code, state, pkce_verifier: current.verifier, redirect_uri: redirectUri });
    await browser.storage.local.set({ ...tokens, authProvider: current.provider });
    await notify({ status: 'signed_in', provider: current.provider });
  } catch {
    await browser.storage.local.remove(tokenKeys);
    await notify({ status: 'error', message: 'We could not complete sign-in. Try again.' });
  }
}

async function logout(): Promise<void> {
  const refreshToken = (await browser.storage.local.get('refreshToken')).refreshToken as string | undefined;
  await browser.storage.local.remove(tokenKeys);
  if (refreshToken) await fetch(`${apiOrigin}/api/auth/logout`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ refresh_token: refreshToken }) }).catch(() => undefined);
  await notify({ status: 'signed_out' });
}

async function hasSession(): Promise<boolean> {
  const values = await browser.storage.local.get(['accessToken', 'accessExpiresAt']);
  return typeof values.accessToken === 'string' && Number(values.accessExpiresAt) > Date.now();
}

async function request(path: string, body: unknown): Promise<any> {
  const response = await fetch(`${apiOrigin}${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  if (!response.ok) throw new Error('request failed');
  return response.json();
}

async function notify(next: PublicState): Promise<void> {
  state = next;
  await browser.runtime.sendMessage({ type: 'auth.stateChanged', state: next }).catch(() => undefined);
}

function randomVerifier(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(32));
  return base64Url(bytes);
}

async function sha256Base64Url(value: string): Promise<string> {
  return base64Url(new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(value))));
}

function base64Url(bytes: Uint8Array): string {
  let value = '';
  bytes.forEach((byte) => { value += String.fromCharCode(byte); });
  return btoa(value).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '');
}

function providerName(provider: Provider): string {
  return provider === 'google' ? 'Google' : 'GitHub';
}

function signedInState(value: unknown): PublicState {
  return value === 'google' || value === 'github' ? { status: 'signed_in', provider: value } : { status: 'signed_in' };
}

async function captureScreenshot(): Promise<{ dataUrl: string; url: string; title: string } | null> {
  try {
    const [tab] = await browser.tabs.query({ active: true, currentWindow: true });
    if (!tab?.id) return null;

    const dataUrl = await browser.tabs.captureVisibleTab(tab.id, { format: 'png' });
    return {
      dataUrl,
      url: tab.url || '',
      title: tab.title || '',
    };
  } catch (error) {
    console.error('Screenshot capture failed:', error);
    return null;
  }
}

async function uploadScreenshot(dataUrl: string, url: string, title: string): Promise<{ success: boolean; error?: string }> {
  try {
    // Convert data URL to blob
    const response = await fetch(dataUrl);
    const blob = await response.blob();

    // Create form data
    const formData = new FormData();
    formData.append('image', blob, 'screenshot.png');
    formData.append('url', url);
    formData.append('title', title);

    // Upload to backend
    const uploadResponse = await authenticatedFetch(`${apiOrigin}/api/screenshots`, {
      method: 'POST',
      body: formData,
    });

    if (!uploadResponse.ok) {
      const error = await uploadResponse.json().catch(() => ({ error: 'Upload failed' }));
      return { success: false, error: error.error || 'Upload failed' };
    }

    return { success: true };
  } catch (error) {
    console.error('Screenshot upload failed:', error);
    return { success: false, error: 'Upload failed' };
  }
}
