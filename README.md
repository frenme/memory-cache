An in memory key value cache for Go with expiry times, a size limit and a memory limit. Use it as a library, the cache package, example has a short program. Or run the server:

    go run ./cmd -port 8080 -max-memory 100MB

It speaks HTTP: /cache/set, /cache/get, /cache/delete, /cache/exists, /cache/keys and /cache/clear, plus /stats and /health. Add -interactive for a prompt instead.
