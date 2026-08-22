# OAuth through the extension callback

OAuth starts from the extension popup but runs in a separate browser tab. The background service worker receives the extension callback, exchanges the authorization code through the backend, stores the resulting session, and allows the popup to continue with the authenticated UI. This keeps the flow alive after the popup closes and gives the extension a stable callback owner.

Each attempt uses a one-time cryptographically random state value and PKCE. The service worker generates the PKCE verifier and SHA-256 challenge, keeps the verifier only in memory, and sends only the challenge when requesting the authorization URL. After the backend returns the state value, the service worker associates it with the verifier for the ten-minute attempt. Unknown, reused, or expired state values are rejected, and the verifier is discarded after completion.

The backend accepts only exact redirect URIs configured for the current environment and rejects every other URI before exchanging the provider authorization code.

## Considered options

- Run the entire provider flow inside the popup. The popup may close during navigation, so it cannot reliably own the callback.
- Use a hosted web login page. The product decision is that login starts and remains part of the extension experience.
