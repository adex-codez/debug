-- name: DeleteExpiredOAuthState :exec
DELETE FROM oauth_states WHERE consumed_at IS NOT NULL OR created_at < $1;

-- name: DeleteRetainedTokens :exec
DELETE FROM refresh_tokens WHERE expires_at < $1 OR revoked_at < $2;
