# OAuth through the extension callback

OAuth starts from the extension popup but runs in a separate browser tab. The background service worker owns the extension callback and the extension session, while the provider-facing callback is handled by the backend. Google and GitHub redirect to their configured HTTPS or localhost callbacks, and the backend redirects the validated one-time state and provider response to the allowlisted extension callback. The background service worker then sends the code and its PKCE verifier to the backend, which exchanges the code and creates the extension session.

Each attempt uses a one-time cryptographically random state value and PKCE. The service worker generates the PKCE verifier and SHA-256 challenge, keeps the verifier only in memory, and sends only the challenge when requesting the authorization URL. After the backend returns the state value, the service worker associates it with the verifier for the ten-minute attempt. Unknown, reused, or expired state values are rejected, and the verifier is discarded after completion.

The backend accepts only exact extension redirect URIs configured for the current environment. Each OAuth state stores both the extension return URI and provider callback URI. Google uses `GOOGLE_REDIRECT_URI` and GitHub uses `GITHUB_REDIRECT_URI` as their provider callbacks; the extension URI is only the final browser return target. The backend rejects unknown, reused, expired, or mismatched state before exchanging the provider authorization code.

## Considered options

- Run the entire provider flow inside the popup. The popup may close during navigation, so it cannot reliably own the callback.
- Use a hosted web login page. The product decision is that login starts and remains part of the extension experience.
- Register the extension callback directly with a provider client. Provider web/server clients require a server-controlled callback, so each backend callback is the registered provider redirect and the extension callback is reached only after backend validation.
