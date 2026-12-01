# Protobuf contracts

Language-neutral API and data contracts live under `proto/`, organized by package and version. The contract includes `starlog.v1.TimelineItem`, a bounded timeline query, and an additive annotation-change synchronization exchange for tags and comments.

Generate language bindings into each language's own module; do not commit generated sources under `proto/`. The CLI checks in its Go bindings so Go builds don't require `protoc`. Regenerate them from the repository root with `protoc` and `protoc-gen-go` v1.36.6 on your `PATH`:

```sh
protoc -I proto --go_out=cli/internal/replicationpb \
  --go_opt=module=github.com/codyconfer/starlog/cli/internal/replicationpb \
  '--go_opt=Mstarlog/v1/timeline.proto=github.com/codyconfer/starlog/cli/internal/replicationpb;replicationpb' \
  starlog/v1/timeline.proto
```

`TimelineReplication.GetTimeline` is exposed as `POST /v1/replication` over HTTP/3 (not gRPC). `TimelineReplication.SyncChanges` is the additive bidirectional tag-change RPC contract; its HTTP mapping is `POST /v1/replication/changes`. Request and successful response bodies are binary protobuf (`application/protobuf`). Both routes require an `Authorization: Bearer …` header.

`SyncChanges` exchanges immutable tag and comment operations. Each origin assigns monotonically increasing, contiguous sequence numbers starting at 1 and unique mutation IDs. Tag `ADD` operations are identified by mutation ID; tag `REMOVE` lists observed add IDs. Comment `ADD` creates a thread entry, `EDIT` targets its comment ID in `observed_add_ids`, and `REMOVE` deletes the observed comment. Concurrent comment edits resolve by the latest event timestamp, then origin ID and sequence. `peer_id` identifies the syncing replica. `received_cursors` declares the highest contiguous sequences already applied by the sender; `accepted_cursors` acknowledges submitted operations committed by the receiver. The response returns operations after the sender's cursors. Receivers must deduplicate mutation IDs and apply operations and cursor advancement atomically. Request count/encoded-size limits and validation are enforced by the transport implementation, not the schema.

`ConnectorActions.ListActions` and `ConnectorActions.InvokeAction` map to `POST /v1/actions/list` and `POST /v1/actions/invoke` over HTTP/3. Both require `Content-Type: application/protobuf` and a separate `Authorization: Bearer …` action credential. List returns connector/action IDs and the target item's required kind. Invoke accepts a connector ID, action ID, and a stored timeline item ID; it succeeds with HTTP 200 and an empty protobuf response. The item must belong to that connector and match the action's kind. A timeout or transport failure can leave the outcome unknown. Do not automatically retry mutations.

Keep field numbers stable. Never reuse removed field numbers or names—reserve them in future schema updates. Use additive changes for compatible evolution and introduce a new package version for breaking changes.
