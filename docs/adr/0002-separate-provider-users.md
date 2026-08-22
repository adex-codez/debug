# Separate users per OAuth provider

Google and GitHub authentication always create and access separate local users. The backend identifies a user by the exact `(provider, provider subject ID)` pair and never links or merges users by email. This makes provider choice predictable and avoids unsafe automatic account merging.
