# Connector plugin protocol (v1)

Starlog runs connector plugins as services; plugins provide timeline data to Starlog. They are not Go `plugin` shared libraries. Any language can implement the protocol.

## HTTP plugin service

Starlog calls the configured plugin's `GET /v1/timeline?from=<RFC3339>&to=<RFC3339>` endpoint with `Accept: application/json`. The plugin response is `application/json`:

```json
{
  "schema_version": 1,
  "items": [{
    "id": "google-calendar:primary/evt_123",
    "source": "google-calendar",
    "kind": "event",
    "search_keyword": "event",
    "title": "Product sync",
    "start_at": "2026-11-27T09:00:00-08:00",
    "end_at": "2026-11-27T09:30:00-08:00",
    "updated_at": "2026-11-26T20:00:00Z",
    "url": "https://calendar.google.com/",
    "status": "confirmed",
    "people": ["alex@example.com"],
    "detail": "Discuss this week's priorities"
  }]
}
```

Only `id`, `source`, `kind`, `title`, and `start_at` are required per item; timestamps are RFC3339 and optional fields may be omitted. IDs must be stable and namespaced. `schema_version` is required. Unknown fields should be ignored by consumers. Return non-2xx for failures; use a bounded response size and request timeout. The host must configure trusted endpoints and credentials explicitly; do not accept arbitrary URLs from plugin payloads.

An item can include `search_keyword`, a short type prefix such as `pr` for a pull request. Use a lowercase ASCII letter followed by zero or more lowercase ASCII letters, digits, underscores, or hyphens. A connector emitting several item types can assign each type its own keyword. In the CLI, `event:sync` matches only items with the `event` keyword whose searchable text contains `sync`; `event:` matches all items with that keyword. Items without a keyword still appear in plain-text searches.

## MQTT

Publish the same envelope on a configured topic, e.g. `starlog/v1/connectors/google-calendar/timeline`. Payload encoding is UTF-8 JSON. Host sends a request envelope containing `request_id`, `from`, and `to` to a configured request topic; connector replies with `request_id`, `schema_version`, and `items` on the configured reply topic. Correlate replies, enforce deadlines, and treat retained/stale responses as invalid unless explicitly designed for streaming. Broker auth/TLS and topic ACLs are deployment configuration.

## Client-invoked actions

A Go connector adapter can implement `timeline.ActionConnector` to declare item-scoped actions via `Actions() []timeline.Action`. The host registers them at startup. Each action supplies a stable ID, display label, matching item kind, and a context-aware handler. The target's source must be the connector's ID. The handler receives a server-stored item and may run concurrently with fetches and other invocations. Prefer operations that set a state, such as marking a task complete, rather than toggling it.

Clients discover and invoke registered actions via the [HTTP/3 protobuf API](../../../proto/README.md). The HTTP JSON and MQTT connector envelopes remain fetch-only. An adapter for a remote service can implement a handler that forwards to a trusted provider; remote payloads cannot register executable handlers.

## Compatibility and security

Version the envelope independently of connector versions. Validate size, required fields, timestamps and IDs at ingress. Use TLS (HTTPS/MQTTS), least-privilege credentials, allowlisted endpoints/topics, and redact secrets/errors in logs. A remote connector cannot be trusted to supply safe terminal text; strip/control-sanitize before rendering.
