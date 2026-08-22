# OAuth login

## Problem Statement

The browser extension currently has no authentication. Users cannot sign in, the popup does not distinguish authenticated from unauthenticated states, and the backend has no identity, session, or OAuth persistence. Because sign-in is mandatory, a user who has not authenticated must see login before any main extension UI.

## Solution

Add mandatory OAuth authentication through Google and GitHub. The popup shows a dedicated sign-in screen until the background service worker reports a valid extension session. Each provider-specific sign-in creates and accesses a separate local user. First-time users are registered through authentication and go directly to the main extension UI.

The popup starts OAuth in a separate browser tab. The background service worker owns the flow, receives the extension callback, and owns all access and refresh tokens. The backend owns provider secrets, generates authorization URLs, exchanges provider authorization codes, verifies provider identities, persists users and sessions, and exposes authenticated API behavior.

## User Stories

1. As an unauthenticated extension user, I want to see a dedicated sign-in screen first, so that I know authentication is required before using the extension.
2. As an unauthenticated extension user, I want to continue with Google, so that I can authenticate with my Google identity.
3. As an unauthenticated extension user, I want to continue with GitHub, so that I can authenticate with my GitHub identity.
4. As a first-time user, I want successful authentication to create my local user immediately, so that I do not have to complete a separate signup form.
5. As a first-time user, I want to go directly to the main extension UI after authentication, so that I can use the product without mandatory onboarding.
6. As a returning user, I want the provider subject ID to find my existing user, so that changed provider email data does not create a duplicate user.
7. As a Google user, I want Google authentication to access only my Google-specific local user, so that Google and GitHub accounts are never merged unexpectedly.
8. As a GitHub user, I want GitHub authentication to access only my GitHub-specific local user, so that provider sign-in methods remain separate.
9. As a user with multiple provider accounts in the browser, I want the provider account chooser every time I start sign-in, so that the wrong account is not selected silently.
10. As a user starting sign-in, I want only one OAuth attempt active at a time, so that competing callbacks cannot replace or race with one another.
11. As a user who cancels provider consent, I want to remain on the sign-in screen with a provider-specific retryable message, so that I can try again.
12. As a user whose provider sign-in fails, I want no local user or partial extension session created, so that failed authentication leaves no inconsistent state.
13. As a user who encounters a backend failure, I want a generic retryable error, so that internal errors, OAuth codes, and token details are not exposed.
14. As a user whose provider is unavailable, I want that provider to remain visible but disabled with a provider-specific message, so that I understand the other provider is still available.
15. As a signed-in user, I want the popup to open directly into the main extension UI, so that I do not see the sign-in screen unnecessarily.
16. As a signed-in user, I want to access logout from the account menu or settings area, so that I can end the current extension session.
17. As a signed-in user, I want logout to avoid signing me out of Google or GitHub, so that my broader browser provider session is unaffected.
18. As a signed-in user, I want logout to clear credentials locally even when the backend is unavailable, so that the extension does not retain active credentials while waiting for the network.
19. As a user with multiple browser profiles or machines, I want independent extension sessions, so that logging out one installation does not log me out everywhere.
20. As a user whose access token expires, I want the service worker to refresh it automatically, so that normal API use does not interrupt me.
21. As a user whose refresh token is invalid or reused, I want the extension to clear credentials and return me to sign-in, so that an invalid session cannot continue accessing protected data.
22. As an authenticated user, I want protected requests to be made through the service worker, so that token attachment and refresh behavior are centralized.
23. As an authenticated user, I want the popup to receive only public authentication state, so that token values never enter popup UI code or runtime messages.
24. As a user, I want my current provider email and verification status displayed from the latest provider data, so that the extension reflects the provider’s current profile.
25. As a user, I want display name and avatar to remain provider-controlled, so that profile ownership is clear and values do not conflict.
26. As an operator, I want Google and GitHub configuration separated by environment, so that development credentials and redirects cannot be used in production.
27. As an operator, I want detailed authentication failures correlated in backend logs, so that incidents can be diagnosed without exposing secrets to users.
28. As a security reviewer, I want exact redirect URI allowlisting, one-time state, and PKCE validation, so that intercepted or redirected OAuth callbacks cannot establish a session.
29. As a security reviewer, I want provider access tokens discarded after identity retrieval, so that the backend stores only the local identity and extension session credentials.
30. As a maintainer, I want expired and consumed OAuth state and old refresh-token records cleaned up, so that persistence does not grow without bound while retaining a useful investigation window.

## Implementation Decisions

- Add backend authentication endpoints for authorization URL creation, OAuth callback completion, token refresh, logout, and current-user retrieval.
- Authorization URL creation is unauthenticated and accepts exactly the provider, PKCE challenge, and exact extension redirect URI.
- Callback completion is unauthenticated and accepts exactly the provider, authorization code, returned state, PKCE verifier, and exact extension redirect URI.
- The backend accepts only fixed providers, `google` and `github`, and exact redirect URIs configured per environment.
- The service worker generates the PKCE verifier and SHA-256 challenge. It keeps the verifier only in short-lived memory keyed by returned state.
- The backend stores a hashed, one-time OAuth state record with provider, redirect URI, PKCE challenge, creation time, and consumed/expired status. State expires after 10 minutes and is consumed atomically.
- The service worker opens the backend-generated authorization URL in a separate browser tab. The provider account chooser is requested on every new sign-in.
- Google uses validated OpenID Connect identity data with issuer and audience checks and minimum identity, email, and basic profile scopes.
- GitHub uses `read:user` and `user:email`, then retrieves the authenticated user and email records server-side.
- Authentication requires a provider email and at least one verified provider email. Email is stored with verification status but never identifies or merges users.
- A provider-specific user is found by the exact `(provider, provider subject ID)` pair. Google and GitHub identities always create separate local users.
- Successful authentication refreshes provider email, verification status, display name, and avatar URL, then atomically creates or refreshes the extension session.
- PostgreSQL is the system of record for users, OAuth identities, OAuth state, extension sessions, and refresh tokens. Use generated local user UUIDs and a database uniqueness constraint on `(provider, provider subject ID)`.
- Access tokens are opaque, last 15 minutes, and are sent as bearer tokens in authorization headers. Refresh tokens are opaque, last 30 days, rotate on successful refresh, and are stored only as hashes with session and family metadata.
- Refresh-token reuse revokes the entire token family. Each successful sign-in creates an independent extension session.
- Logout revokes only the current session, clears credentials through the service worker, and returns the popup to sign-in. Local logout completes if backend revocation fails, with no persistent revocation retry in the first release.
- Authenticated requests go through the service worker. One `401` triggers one refresh and one retry; failure clears credentials, revokes the family when possible, and notifies the popup.
- Popup and service worker communication uses an explicit runtime-message protocol covering `auth.getState`, `auth.start`, `auth.logout`, sign-in completion, session expiry, logout, and provider errors. Tokens never cross this boundary.
- The popup shows loading until auth state is known, then shows either the dedicated sign-in screen or the main UI. Provider buttons are disabled during an OAuth attempt and re-enabled after completion or failure.
- Provider outages leave the affected button visible and disabled with a provider-specific message. Other provider actions remain available.
- Authentication endpoints use strict validation, rate limits, request size limits, generic client errors, correlation IDs, and environment-specific CORS. Production authentication requires HTTPS.
- Logs must not contain authorization codes, access tokens, refresh tokens, PKCE verifiers, or full emails.
- Add environment configuration for provider credentials, provider endpoints, extension origins, redirect URIs, token signing/storage settings, and API origins. Google and GitHub development applications remain separate from production applications.
- Target Chrome-based browsers for the first release. Use only the browser permissions required by the selected callback API.
- Add an authenticated current-user endpoint returning only the current provider profile snapshot. No separate session-health endpoint is required.
- Periodically clean expired or consumed OAuth state. Retain expired and revoked refresh-token records for a security-investigation window before cleanup.

## Testing Decisions

- Tests should assert externally observable behavior at the highest available seam. They should not assert provider SDK internals, SQL implementation details, token plaintext, or private service-worker helper structure.
- The primary backend seam is HTTP-level authentication behavior using fake Google and GitHub provider HTTP servers. It covers authorization URL creation, callback completion, identity lookup, profile refresh, session creation, refresh, logout, and current-user behavior.
- Backend tests cover exact redirect URI rejection, unknown provider rejection, state expiry, state reuse, provider/state mismatch, PKCE mismatch, missing email, missing verified email, provider failures, separate Google/GitHub users, provider subject ID lookup, atomic user/session creation, generic errors, rate-limit behavior, refresh rotation, refresh-token reuse detection, logout during backend failure, and safe logging.
- The primary extension seam is the service-worker runtime-message protocol. Tests cover auth state loading, one active OAuth attempt, provider account selection parameters, in-memory PKCE verifier handling, callback completion, token isolation, auth-state notifications, one refresh-and-retry cycle, session expiry, cancellation, outage presentation, and logout.
- Add focused popup behavior tests for loading, dedicated sign-in, provider-specific errors, disabled buttons, authenticated main UI, and logout transition.
- Existing health-handler tests are the repository’s prior art for HTTP handler behavior. The new backend tests should follow that externally visible handler-testing style while adding fake provider servers and database-backed integration coverage where required by transaction behavior.
- Provider calls in automated tests use contract-shaped fakes or HTTP test servers. Real Google and GitHub credentials are reserved for a separate manual smoke test.

## Out of Scope

- Password login, password reset, email verification outside provider data, or local email login.
- Linking, merging, or unlinking Google and GitHub identities.
- Matching users by email address.
- Mandatory or optional onboarding after first authentication.
- Anonymous extension access.
- Hosted web login pages or popup-embedded provider navigation.
- Account deletion, email editing, local display-name/avatar editing, invitations, roles, organizations, or sign-out-all-devices.
- Persisted logout-revocation retry queues.
- Provider refresh-token storage after callback completion.
- JWT access tokens, provider access-token persistence, or token values in URLs and popup messages.
- Firefox support unless separately implemented and tested.
- A separate session-health endpoint.

## Further Notes

- The repository is currently a starter WXT React extension and Go/Gin server. There are no existing auth routes, user migrations, query files, frontend auth state, background service-worker source, or OAuth dependencies.
- The implementation should add the smallest coherent backend and extension modules needed to establish the HTTP and runtime-message seams described above.
- The extension callback API and required permissions must be confirmed against the targeted Chrome-based browser implementation during development.
