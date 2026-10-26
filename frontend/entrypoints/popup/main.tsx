import React from 'react';
import { createRoot } from 'react-dom/client';
import './style.css';

type Provider = 'google' | 'github';
type Profile = { provider: Provider; subject: string; email: string; email_verified: boolean; display_name: string; avatar_url: string };
type AuthState = { status: string; provider?: Provider; profile?: Profile; message?: string };
type Message = { id: string; text: string; time: string };
type ScreenshotData = { dataUrl: string; url: string; title: string };
type Toast = { id: string; message: string; type: 'success' | 'error' };

function Popup() {
  const [state, setState] = React.useState<AuthState>({ status: 'loading' });
  const [screen, setScreen] = React.useState<'home' | 'settings'>('home');
  const [screenshot, setScreenshot] = React.useState<ScreenshotData | null>(null);
  const [uploading, setUploading] = React.useState(false);
  const [toasts, setToasts] = React.useState<Toast[]>([]);

  React.useEffect(() => {
    browser.runtime.sendMessage({ type: 'auth.getState' }).then(setState).catch(() => setState({ status: 'error', message: 'We could not check your session.' }));
    const listener = (message: { type?: string; state?: typeof state }) => {
      if (message.type === 'auth.stateChanged' && message.state) setState(message.state);
    };
    browser.runtime.onMessage.addListener(listener);
    return () => browser.runtime.onMessage.removeListener(listener);
  }, []);

  React.useEffect(() => {
    if (state.status !== 'signed_in' || state.profile) return;
    browser.runtime.sendMessage({ type: 'auth.getProfile' }).then((response: { profile?: Profile }) => {
      if (response.profile) setState((current) => ({ ...current, provider: response.profile?.provider, profile: response.profile }));
    }).catch(() => undefined);
  }, [state.profile, state.status]);

  const addToast = (message: string, type: 'success' | 'error') => {
    const id = Date.now().toString();
    setToasts((current) => [...current, { id, message, type }]);
    setTimeout(() => setToasts((current) => current.filter((t) => t.id !== id)), 3000);
  };

  const handleScreenshot = async () => {
    try {
      const result = await browser.runtime.sendMessage({ type: 'screenshot.capture' });
      if (result?.dataUrl) {
        setScreenshot(result);
      } else {
        addToast('Failed to capture screenshot', 'error');
      }
    } catch {
      addToast('Failed to capture screenshot', 'error');
    }
  };

  const handleUpload = async () => {
    if (!screenshot) return;
    setUploading(true);
    try {
      const response = await browser.runtime.sendMessage({
        type: 'screenshot.upload',
        dataUrl: screenshot.dataUrl,
        url: screenshot.url,
        title: screenshot.title,
      });
      if (response?.success) {
        addToast('Screenshot saved', 'success');
        setScreenshot(null);
      } else {
        addToast(response?.error || 'Failed to upload screenshot', 'error');
      }
    } catch {
      addToast('Failed to upload screenshot', 'error');
    } finally {
      setUploading(false);
    }
  };

  const handleDiscard = () => {
    setScreenshot(null);
  };

  if (state.status === 'loading') return <main className="popup"><p className="description">Checking your session...</p></main>;
  if (state.status !== 'signed_in') return <SignIn state={state} onStateChange={setState} />;
  if (screen === 'settings') return <Settings onBack={() => setScreen('home')} />;
  return (
    <main className="popup">
      <Header profile={state.profile} onSettings={() => setScreen('settings')} />
      <CaptureActions onScreenshot={handleScreenshot} capturing={uploading} />
      <MessagesSection />
      {screenshot && (
        <ScreenshotPreview
          screenshot={screenshot}
          uploading={uploading}
          onUpload={handleUpload}
          onDiscard={handleDiscard}
        />
      )}
      {toasts.length > 0 && (
        <div className="toast-container">
          {toasts.map((toast) => (
            <div key={toast.id} className={`toast toast-${toast.type}`}>
              {toast.message}
            </div>
          ))}
        </div>
      )}
    </main>
  );
}

function Header({ profile, onSettings }: { profile?: Profile; onSettings: () => void }) {
  const [open, setOpen] = React.useState(false);
  const menuRef = React.useRef<HTMLDivElement>(null);

  React.useEffect(() => {
    if (!open) return;
    const closeOnOutsideClick = (event: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(event.target as Node)) setOpen(false);
    };
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', closeOnOutsideClick);
    document.addEventListener('keydown', closeOnEscape);
    return () => {
      document.removeEventListener('mousedown', closeOnOutsideClick);
      document.removeEventListener('keydown', closeOnEscape);
    };
  }, [open]);

  return (
    <header className="header">
      <div className="brand"><img src="/icon.svg" alt="" /><span>Debug</span></div>
      <div className="ready"><span className="ready-dot" aria-hidden="true"></span>Ready</div>
      <div className="user-menu" ref={menuRef}>
        <button className="user-menu-trigger" type="button" aria-expanded={open} aria-haspopup="menu" aria-label="Open user menu" onClick={() => setOpen((current) => !current)}>
          <span className="user-avatar" aria-hidden="true"><ProfileImage profile={profile} /></span>
          <svg className={`chevron ${open ? 'is-open' : ''}`} viewBox="0 0 12 8" aria-hidden="true"><path d="m1 1 5 5 5-5" /></svg>
        </button>
        {open && (
          <div className="user-menu-popover" role="menu">
            <div className="user-menu-heading">Account</div>
            <button className="menu-action" role="menuitem" type="button" onClick={() => { setOpen(false); onSettings(); }}><SettingsIcon />Settings</button>
            <button className="menu-action sign-out" role="menuitem" type="button" onClick={() => void browser.runtime.sendMessage({ type: 'auth.logout' })}><SignOutIcon />Sign out</button>
          </div>
        )}
      </div>
    </header>
  );
}

function CaptureActions({ onScreenshot, capturing }: { onScreenshot: () => void; capturing: boolean }) {
  return (
    <div className="capture-actions">
      <div className="capture-brackets" aria-hidden="true">[ ]</div>
      <button className="capture-btn" type="button" onClick={onScreenshot} disabled={capturing}>
        <span className="capture-icon"><ScreenshotIcon /></span>
        <span className="capture-label">Screenshot</span>
      </button>
      <button className="capture-btn" type="button" disabled>
        <span className="capture-icon"><RecordIcon /></span>
        <span className="capture-label">Record</span>
      </button>
    </div>
  );
}

function MessagesSection() {
  const [messages] = React.useState<Message[]>([]);

  return (
    <div className="messages-section">
      <div className="messages-header">
        <span className="messages-title">Recent messages</span>
        <span className="messages-count">{messages.length}</span>
      </div>
      {messages.length === 0 ? (
        <p className="messages-empty">Nothing captured yet.</p>
      ) : (
        <div className="message-list">
          {messages.map((msg) => (
            <div className="message-card" key={msg.id}>
              <div className="message-time">{msg.time}</div>
              <div className="message-preview">{msg.text}</div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function ScreenshotPreview({ screenshot, uploading, onUpload, onDiscard }: { screenshot: ScreenshotData; uploading: boolean; onUpload: () => void; onDiscard: () => void }) {
  return (
    <div className="modal-overlay">
      <div className="modal">
        <div className="modal-header">
          <span className="modal-title">Screenshot Preview</span>
          <button className="modal-close" type="button" onClick={onDiscard} aria-label="Close preview">&times;</button>
        </div>
        <div className="modal-body">
          <img src={screenshot.dataUrl} alt="Screenshot preview" className="screenshot-preview-image" />
          <div className="screenshot-meta">
            <div className="meta-item">
              <span className="meta-label">URL:</span>
              <span className="meta-value" title={screenshot.url}>{screenshot.url}</span>
            </div>
            <div className="meta-item">
              <span className="meta-label">Title:</span>
              <span className="meta-value" title={screenshot.title}>{screenshot.title}</span>
            </div>
          </div>
        </div>
        <div className="modal-footer">
          <button className="btn-secondary" type="button" onClick={onDiscard} disabled={uploading}>
            Discard
          </button>
          <button className="btn-primary" type="button" onClick={onUpload} disabled={uploading}>
            {uploading ? <span className="spinner" /> : 'Upload'}
          </button>
        </div>
      </div>
    </div>
  );
}

function ScreenshotIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <rect x="3" y="3" width="18" height="18" rx="2" />
      <circle cx="12" cy="12" r="3" />
    </svg>
  );
}

function RecordIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M12 2a10 10 0 1 0 10 10A10 10 0 0 0 12 2Z" />
      <circle cx="12" cy="12" r="4" fill="currentColor" stroke="none" />
    </svg>
  );
}

function ProfileImage({ profile }: { profile?: Profile }) {
  const [failed, setFailed] = React.useState(false);
  if (profile?.avatar_url && !failed) return <img src={profile.avatar_url} alt="" onError={() => setFailed(true)} />;
  return <ProviderIcon provider={profile?.provider} />;
}

function ProviderIcon({ provider }: { provider?: Provider }) {
  if (provider === 'github') return <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2.5a9.5 9.5 0 0 0-3 18.51c.48.09.65-.21.65-.46v-1.78c-2.65.58-3.21-1.12-3.21-1.12-.44-1.1-1.06-1.4-1.06-1.4-.87-.6.07-.59.07-.59.96.07 1.47.99 1.47.99.85 1.47 2.22 1.05 2.76.8.09-.62.33-1.05.6-1.29-2.12-.24-4.35-1.06-4.35-4.72 0-1.04.37-1.89.98-2.56-.1-.24-.42-1.21.09-2.52 0 0 .8-.26 2.62.98A9.1 9.1 0 0 1 12 7.02c.81 0 1.63.11 2.4.33 1.82-1.24 2.62-.98 2.62-.98.51 1.31.19 2.28.09 2.52.61.67.98 1.52.98 2.56 0 3.67-2.23 4.48-4.36 4.71.34.3.64.87.64 1.76v2.61c0 .25.17.55.65.46A9.5 9.5 0 0 0 12 2.5Z" /></svg>;
  if (provider === 'google') return <svg viewBox="0 0 24 24" aria-hidden="true"><path fill="#4285f4" d="M21.6 12.23c0-.67-.06-1.32-.17-1.93H12v3.65h5.38a4.6 4.6 0 0 1-1.99 3.02v2.51h3.23c1.89-1.74 2.98-4.3 2.98-7.25Z" /><path fill="#34a853" d="M12 22c2.7 0 4.96-.9 6.62-2.52l-3.23-2.51c-.9.6-2.04.96-3.39.96-2.61 0-4.82-1.76-5.61-4.13H3.05v2.59A10 10 0 0 0 12 22Z" /><path fill="#fbbc05" d="M6.39 13.8A6 6 0 0 1 6.07 12c0-.62.11-1.23.32-1.8V7.61H3.05A10 10 0 0 0 2 12c0 1.61.39 3.13 1.05 4.39l3.34-2.59Z" /><path fill="#ea4335" d="M12 6.07c1.47 0 2.79.51 3.83 1.51l2.87-2.87C16.95 3.02 14.7 2 12 2a10 10 0 0 0-8.95 5.61l3.34 2.59C7.18 7.83 9.39 6.07 12 6.07Z" /></svg>;
  return <span className="provider-initial">?</span>;
}

function SettingsIcon() { return <svg className="menu-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="m9.4 3.4-.4 1.9a7.4 7.4 0 0 0-1.7 1l-1.8-.8-1.6 2.8 1.5 1.2a7.5 7.5 0 0 0 0 2l-1.5 1.2 1.6 2.8 1.8-.8a7.4 7.4 0 0 0 1.7 1l.4 1.9h3.2l.4-1.9a7.4 7.4 0 0 0 1.7-1l1.8.8 1.6-2.8-1.5-1.2a7.5 7.5 0 0 0 0-2l1.5-1.2-1.6-2.8-1.8.8a7.4 7.4 0 0 0-1.7-1l-.4-1.9H9.4Z" /><circle cx="11" cy="11.5" r="2.5" /></svg>; }
function SignOutIcon() { return <svg className="menu-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M13 4H5v16h8M10 12h10m-3-3 3 3-3 3" /></svg>; }

function Settings({ onBack }: { onBack: () => void }) {
  return (
    <main className="popup">
      <div className="settings-header">
        <button className="back-link" type="button" onClick={onBack} aria-label="Back to capture screen">&larr; Back</button>
        <span className="settings-label">Settings</span>
      </div>
      <p className="eyebrow">Preferences</p>
      <h1>Your workspace.</h1>
      <p className="description">Settings for your Debug extension will appear here as they become available.</p>
    </main>
  );
}

function SignIn({ state, onStateChange }: { state: { status: string; message?: string }; onStateChange: React.Dispatch<React.SetStateAction<{ status: string; message?: string }>> }) {
  const [busy, setBusy] = React.useState(false);
  const signIn = async (provider: 'google' | 'github') => { setBusy(true); try { const next = await browser.runtime.sendMessage({ type: 'auth.start', provider }); if (next?.status && next.status !== 'loading') { setBusy(false); onStateChange(next); } } catch { setBusy(false); onStateChange({ status: 'error', message: 'We could not start sign-in. Try again.' }); } };
  return <main className="popup"><div className="brand"><img src="/icon.svg" alt="" /><span>Debug</span></div><h1>Sign in</h1><p className="description">Capture screenshots and page interactions for an AI agent to diagnose and solve browser issues.</p>{state.message && <p className="error">{state.message}</p>}<div className="provider-actions"><button disabled={busy} type="button" onClick={() => void signIn('google')}>Continue with Google</button><button disabled={busy} type="button" onClick={() => void signIn('github')}>Continue with GitHub</button></div></main>;
}

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
  <Popup />
  </React.StrictMode>,
);
