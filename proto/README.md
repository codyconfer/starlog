# Protobuf API

The source of truth for Starlog's protobuf messages and service definitions is
[`starlog/v1/timeline.proto`](schema/starlog/v1/timeline.proto), pinned as the
`codyconfer/starlog.proto` Git submodule. Generated Go code is checked in at
`internal/replicationpb/timeline.pb.go`.

After cloning, initialize the schema submodule, then regenerate from the
repository root with `protoc` and `protoc-gen-go` on `PATH`:

```sh
git submodule update --init --recursive
protoc -I proto/schema --go_out=. \
  --go_opt=module=github.com/codyconfer/starlog \
  starlog/v1/timeline.proto
```

The `protoc-gen-go` plugin version should match the protobuf runtime version in
`go.mod` (currently v1.36.12). Install it with:

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
```
