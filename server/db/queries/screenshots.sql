-- name: InsertScreenshot :exec
INSERT INTO screenshots (id, user_id, url, title, storage_key, content_type, file_size, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListScreenshotsByUser :many
SELECT id, user_id, url, title, storage_key, content_type, file_size, created_at
FROM screenshots
WHERE user_id = $1
ORDER BY created_at DESC;
