# Opaque rotating extension tokens

The extension uses short-lived opaque access tokens and rotating refresh tokens rather than JWTs. The backend stores token hashes, can revoke individual sessions, and revokes a refresh-token family when it detects token reuse.
