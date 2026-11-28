# Protobuf contracts

Language-neutral API and data contracts live under `proto/`, organized by package and version. The initial contract is `starlog.v1.TimelineItem` plus a bounded timeline query request/response.

Generate language bindings into each language's own module; do not commit generated sources here. Keep field numbers stable. Never reuse removed field numbers or names—reserve them in future schema updates. Use additive changes for compatible evolution and introduce a new package version for breaking changes.
