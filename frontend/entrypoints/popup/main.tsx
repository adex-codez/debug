import React from 'react';
import { createRoot } from 'react-dom/client';
import './style.css';

function Popup() {
  const [state, setState] = React.useState<{ status: string; message?: string }>({ status: 'loading' });

  React.useEffect(() => {
    browser.runtime.sendMessage({ type: 'auth.getState' }).then(setState).catch(() => setState({ status: 'error', message: 'We could not check your session.' }));
    const listener = (message: { type?: string; state?: typeof state }) => {
      if (message.type === 'auth.stateChanged' && message.state) setState(message.state);
    };
    browser.runtime.onMessage.addListener(listener);
    return () => browser.runtime.onMessage.removeListener(listener);
  }, []);

  if (state.status === 'loading') return <main className="popup"><p>Checking your session...</p></main>;
  if (state.status !== 'signed_in') return <SignIn state={state} onStateChange={setState} />;
  return (
    <main className="popup">
      <div className="brand"><img src="/icon.svg" alt="" /><span>Debug</span></div>
      <p className="eyebrow">Authenticated</p>
      <h1>Capture the problem.</h1>
      <p className="description">Take a screenshot or record page interactions, then send the evidence to an AI agent to solve it.</p>
      <button type="button" onClick={() => browser.runtime.sendMessage({ type: 'auth.logout' })}>Log out</button>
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
