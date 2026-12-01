# Running Starlog as a service

The CLI can run the connector host and expose an HTTP API for native/web clients:

```sh
STARLOG_ADDR=127.0.0.1:8765 STARLOG_TOKEN=dev-secret go run . serve
```

`GET /healthz` returns 204. `GET /v1/timeline?from=<RFC3339>&to=<RFC3339>` returns `{ "schema_version": 1, "items": [...] }`, as defined in [plugin_protocol.md](plugin_protocol.md). If `STARLOG_TOKEN` is set, pass `Authorization: Bearer <token>`. Partial connector failures are marked with `X-Starlog-Partial: true`; if every connector fails, the API returns 502. `POST /v1/device-registrations` and `POST /v1/device-registrations/poll` implement client enrollment; the server operator approves the displayed short code in the console. Configure HTTPS at a trusted reverse proxy for non-loopback deployments. The CLI enrollment command uses the HTTP/3 listener; do not expose this development service directly to an untrusted network.

Connector adapters are registered by the host process. A third-party connector can run as an independent service and provide an adapter that fetches from it; the host then normalizes and serves the result to client applications. The HTTP connector protocol and host API share the same timeline envelope.
