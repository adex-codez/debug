import React from 'react';
import { createRoot } from 'react-dom/client';
import './style.css';

function Popup() {
  return (
    <main className="popup">
      <p className="eyebrow">WXT + React</p>
      <h1>Browser Extension</h1>
      <p className="description">
        Your extension is ready for development.
      </p>
      <button type="button" onClick={() => alert('Hello from your extension!')}>
        Test extension
      </button>
    </main>
  );
}

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <Popup />
  </React.StrictMode>,
);
