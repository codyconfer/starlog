# Protobuf contracts

Language-neutral API and data contracts live under `proto/`, organized by package and version. The initial contract is `starlog.v1.TimelineItem` plus a bounded timeline query request/response.

Generate language bindings into each language's own module; do not commit generated sources under `proto/`. The CLI checks in its Go bindings so Go builds don't require `protoc`. Regenerate them from the repository root with `protoc` and `protoc-gen-go` v1.36.6 on your `PATH`:

```sh
protoc -I proto --go_out=cli/internal/replicationpb \
  --go_opt=module=github.com/codyconfer/starlog/cli/internal/replicationpb \
  '--go_opt=Mstarlog/v1/timeline.proto=github.com/codyconfer/starlog/cli/internal/replicationpb;replicationpb' \
  starlog/v1/timeline.proto
```

`TimelineReplication.GetTimeline` is exposed as `POST /v1/replication` over HTTP/3 (not gRPC). The request and successful response bodies are binary protobuf (`application/protobuf`); the time range is `[from, to)`. Requests require an `Authorization: Bearer …` header.

 Keep field numbers stable. Never reuse removed field numbers or names—reserve them in future schema updates. Use additive changes for compatible evolution and introduce a new package version for breaking changes.
