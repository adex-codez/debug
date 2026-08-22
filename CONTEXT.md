# Identity context

This context defines the people and login identities used by the browser extension.

## Language

**User**:
A local person record created by one provider-specific sign-in method. Google and GitHub sign-ins create separate users, even when the provider emails match.
_Avoid_: Account, profile

**OAuth identity**:
A login identity issued by one external provider, such as Google or GitHub, that creates and accesses one local user. OAuth identities are never linked or merged.
_Avoid_: Provider account, social account

**Provider subject ID**:
The stable identifier assigned to a user by an OAuth provider. The provider name and subject ID together identify the local user on later sign-ins; email is not the login key.
_Avoid_: OAuth email, provider email

**Provider email**:
The email address returned by an OAuth provider, stored with its verification status. It is user data, not an identity key.
_Avoid_: Login email

**Registration through authentication**:
The first successful OAuth authentication creates the local user immediately; there is no separate signup step.
_Avoid_: Signup flow

**First-time user**:
A user whose first successful OAuth authentication has just created their local user. They go directly to the main extension UI without mandatory onboarding.
_Avoid_: New account, onboarding user

**OAuth session**:
The authenticated session that lets the extension act for one local user after the backend validates an OAuth callback. The backend owns provider secrets and the extension never exchanges provider authorization codes directly.
_Avoid_: Provider token, OAuth token

**Access token**:
A short-lived credential the extension presents when calling authenticated backend routes.
_Avoid_: Session token

**Refresh token**:
A longer-lived, rotating credential held by the extension's background service worker to obtain a new access token. Logout or refresh failure invalidates the stored session.
_Avoid_: Permanent token

**Extension session**:
The session between the extension and the backend. Logging out revokes this session and clears its credentials without signing the user out of the OAuth provider.
_Avoid_: Provider session

**Authentication failure**:
A cancelled or failed OAuth attempt that creates neither a user nor a partial extension session. The popup stays on the dedicated sign-in screen and allows another attempt.
_Avoid_: Partial signup, incomplete account

**Provider account selection**:
The provider chooser shown at the start of every new sign-in. It lets the person choose the Google or GitHub identity explicitly instead of silently reusing an active provider session.
_Avoid_: Silent provider reuse

**OAuth attempt**:
A single in-progress provider sign-in from button click through callback success, cancellation, or failure. The extension allows only one OAuth attempt at a time.
_Avoid_: Concurrent login, parallel sign-in

**Token owner**:
The background service worker, which alone stores and accesses extension access and refresh tokens. Popup code requests authentication state or actions without receiving token values.
_Avoid_: Popup token storage

**Authentication completion**:
The atomic backend operation that finds or creates the provider-specific user and creates its extension session after provider identity verification. On failure, it leaves neither a new user nor a session.
_Avoid_: Partial registration

**OAuth attempt expiry**:
The ten-minute limit on an in-progress OAuth attempt. A callback after that limit is rejected and requires a new attempt.
_Avoid_: Stale login attempt

**Access token lifetime**:
An access token lasts 15 minutes and is replaced through the refresh flow when it expires.
_Avoid_: Long-lived access credential

**Refresh token lifetime**:
A refresh token lasts 30 days and rotates after every successful refresh. Reuse detection revokes the complete refresh-token family.
_Avoid_: Permanent session credential

**Provider identity key**:
The exact pair of OAuth provider and provider subject ID used to find a local user. Email is never used as a matching or merging key.
_Avoid_: Email identity key

**Provider profile snapshot**:
The latest provider email, email verification status, display name, and avatar URL stored after a successful sign-in. These fields may change; the provider subject ID does not.
_Avoid_: Immutable profile, Login identity data

**Provider-controlled profile**:
The display name and avatar shown by the extension come from the OAuth provider and cannot be edited locally.
_Avoid_: Local profile, Editable profile

**Required provider**:
Google and GitHub are both part of the first-release sign-in contract. If one provider is unavailable, only that provider's sign-in action is disabled.
_Avoid_: Optional provider

**Provider outage**:
A provider-specific unavailability state shown on the sign-in screen while that provider's button remains visible but disabled. The message identifies the affected provider and the other provider remains usable.
_Avoid_: Hidden provider, Global sign-in outage

**Authentication error**:
A generic retryable message shown on the dedicated sign-in screen when the backend cannot complete authentication. Detailed causes are logged on the backend with a correlation ID; provider secrets, OAuth codes, token details, and internal errors are never shown to the user.
_Avoid_: Internal auth error, Raw OAuth error

**Logout**:
The user action in the authenticated UI's account menu or settings area that revokes the extension session, clears stored credentials through the background service worker, and returns to the dedicated sign-in screen.
_Avoid_: Provider sign-out

**Expired extension session**:
An extension session whose access token cannot be renewed with its refresh token. The background service worker clears both credentials, revokes the refresh-token family when possible, and notifies the popup.
_Avoid_: Anonymous fallback

**Local logout completion**:
Logout clears extension credentials and returns to the sign-in screen even when the backend cannot confirm revocation. The service worker may retry revocation later, but it never keeps credentials waiting for the server.
_Avoid_: Failed logout, Server-dependent logout

**Revocation retry**:
The first release does not persist pending logout revocations for later retry. If the backend is unreachable, local logout still completes and server-side token expiry provides the fallback.
_Avoid_: Durable logout queue

**Extension session scope**:
A user can have multiple active extension sessions across browser profiles or machines. Each successful sign-in creates one session, and logout revokes only the current session.
_Avoid_: Single-device session, Global logout

**OAuth callback**:
The callback data sent by the background service worker to the backend: provider, one-time state, PKCE code verifier, and extension redirect URI. The backend validates this data before creating the extension session, without requiring an existing session.
_Avoid_: Authenticated callback, Popup callback

**Authorization URL**:
A one-time provider sign-in URL generated by the backend with provider parameters, state, and a PKCE challenge. The service worker requests and opens it; the extension does not construct provider URLs.
_Avoid_: Client-built OAuth URL

**PKCE verifier**:
A short-lived secret generated and held only in the background service worker's memory for one OAuth attempt. The service worker sends its derived challenge to the backend and sends the verifier only when completing the callback.
_Avoid_: Persisted verifier, Popup verifier

**Authorization URL request**:
An unauthenticated request containing exactly the provider, PKCE challenge, and exact extension redirect URI. The backend validates these values, creates the one-time state, and returns the authorization URL.
_Avoid_: Session-bound authorization request

**OAuth state record**:
A short-lived backend record containing a hashed one-time state, provider, redirect URI, PKCE challenge, creation time, and consumed or expired status. The backend expires it after ten minutes and consumes it atomically.
_Avoid_: Reusable OAuth state, Client-only state

**PKCE challenge record**:
The PKCE challenge stored with an OAuth state record and used by the backend during provider code exchange with the verifier from the service worker.
_Avoid_: Backend verifier, Unchecked PKCE

**Callback completion request**:
An unauthenticated request containing exactly the provider, authorization code, returned state, PKCE verifier, and exact extension redirect URI. The backend validates these values before exchanging the code or creating an extension session.
_Avoid_: Partial callback, Token-bearing callback request

**Provider-specific user**:
A local user identified by exactly one provider identity key. Google and GitHub users remain separate even when their provider emails match.
_Avoid_: Unified social account, Merged user

**Current provider profile**:
The stored email, verification status, display name, and avatar URL returned by the user's provider on the latest successful sign-in. These fields are provider-controlled.
_Avoid_: Local profile

**Current extension session**:
The one session represented by the credentials held by the current extension installation. Logout revokes this session only; other sessions remain active.
_Avoid_: Global session, Device-independent session
