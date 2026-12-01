# Starlog

Nx workspace for the Starlog Go CLI and shared API contracts. Install Node.js/npm and Go, then run `npm install` once.

## Make commands

```sh
make install   # install Nx dependencies
make projects  # list discovered Nx projects
make test      # test all projects
make lint      # lint/vet all projects
make build     # build all projects
make clean     # reset Nx cache and daemon state
```

## Client apps as submodules

Add client repositories under `clients/<name>` as Git submodules. Each client should include an Nx `project.json` (or supported package manifest) defining its targets. Nx discovers projects from the files present in the checkout; an uninitialized submodule has no project files and is naturally skipped. Initialize a selected app with:

```sh
git submodule update --init clients/<name>
```

Avoid hard-coding optional client paths in root targets. To initialize all submodules, use `git submodule update --init --recursive`.

The existing Go CLI is the `cli` Nx project. Protobuf contracts live in `proto/` (see `proto/README.md`).

## Filter the timeline

In the CLI, press `/` and enter `pr:timeline` to find pull requests containing `timeline`, or `pr:` to show all pull requests. Prefixes and search text are case-insensitive. Connectors choose a keyword per item type (`pr`, `issue`, `event`, `task`, or `note` for the built-in items). Plain text searches across all types. Open `/` again to add a filter; items must match every submitted filter.

Entries stored before keywords were added need to be refreshed or pulled again before they match a keyword filter.

## Comment on timeline items

In the timeline, press `c` to add a comment to the selected item. Press `e` to manage its comments: use the arrow keys to select, Enter to edit, `d` to delete, and Esc to close. Comments are stored locally and exchanged with the bidirectional `starlog replicate -changes` sync, like tags. A concurrent edit resolves by event timestamp, then replica ID and sequence.

## Connect services

Run `starlog connect` for an interactive connector setup, or choose one directly with `starlog connect github` or `starlog connect google-tasks`. GitHub uses the GitHub CLI: install `gh` and run `gh auth login`; Starlog uses that same `gh` login when the server starts. Google Tasks prompts for a list ID and an OAuth access token with the `https://www.googleapis.com/auth/tasks` scope. Token input is hidden and the token is stored in the OS keychain; Google access tokens expire, so reconnect with a fresh token when needed. Connector settings are saved in the Starlog config, and the server must run as the same OS user to access its keychain credentials.

## Register client devices

Run `starlog register [-name device-name] [-ca root.pem] https://server-host:port` on the client. The client displays an 8-character code; the server console displays the same code and device name. Verify they match, then type the code into the server console to approve. The client waits for approval and saves its unique bearer credential in its Starlog config (file permissions are restricted to the current user). Cancel with Ctrl-C and retry if the code expires after five minutes.

The CLI registration command connects over HTTP/3, so start `serve -quic` with a TLS certificate and key; registered credentials then work for QUIC replication. The same registration API is also exposed on `serve -http` for HTTP clients, but that listener is plain HTTP and should only be exposed through a trusted TLS reverse proxy. Do not expose the development HTTP listener directly to an untrusted network. Server-side credential hashes are stored in `device_tokens.json` under the Starlog user config directory. Existing static `token` configurations remain accepted as bootstrap credentials. `STARLOG_CONFIG` selects the client's config when registering.

## Replicate a timeline over QUIC

For manual/shared-token setups, set the same `token` in the server and client JSON configs. Registered clients use their generated device credential as the client `token`. Use `STARLOG_CONFIG` to select separate configs and set a different `database_path` for each when testing on one machine. From `cli/`:

```sh
STARLOG_CONFIG=/path/to/server.json go run ./cmd/serve -quic 127.0.0.1:8766 -tls-cert server.pem -tls-key server-key.pem
STARLOG_CONFIG=/path/to/client.json go run ./cmd/starlog replicate -days 3 -ca root.pem https://127.0.0.1:8766
# Exchange tag edits in both directions on subsequent runs:
STARLOG_CONFIG=/path/to/client.json go run ./cmd/starlog replicate -changes -ca root.pem https://127.0.0.1:8766
```

The address must match the certificate. Omit `-ca` if the certificate is already trusted by the system. QUIC uses UDP; the existing `-http` listener is optional and independent.

By default, `replicate` pulls a bounded snapshot of the server's stored timeline. It upserts entries by ID and replaces their local tags; it does not push edits or delete entries missing from a snapshot. The `-changes` mode instead exchanges incremental tag additions/removals in both directions, retaining per-peer cursors in the local database. It does not replicate timeline item fields or deletions. For a new replica, pull the initial snapshot before making local tag edits; later snapshot pulls can still replace local tags.

## Run connector actions over QUIC

To enable actions, set a separate, random `action_token` in the server and authorized clients' JSON configs. It must differ from the replication `token`. Share it only with clients you trust to run every registered action against the server's timeline; there are no per-user or per-action permissions.

For Google Tasks, enable the Google Tasks API and set `google_tasks_list_id` on the server to a task list ID (or `@default`). Start `serve` as above with `STARLOG_GOOGLE_TASKS_ACCESS_TOKEN` set in the **server's** environment. Use a Google OAuth access token with the `https://www.googleapis.com/auth/tasks` scope. Starlog does not acquire or renew this token; restart with a fresh one when it expires. Clients never need the Google credential.

```sh
# Use the exact item ID from a replicated timeline snapshot.
go run ./cmd/starlog actions list -ca root.pem https://127.0.0.1:8766
go run ./cmd/starlog actions invoke -ca root.pem https://127.0.0.1:8766 google-tasks complete "$item_id"
```

Completion updates Google Tasks. Replicated snapshots reflect the new status after the next successful server sync; set `sync_interval_seconds` for periodic updates. The server imports tasks updated within its sync window (currently two days back). If the client reports an unknown outcome, check the task in Google before trying again; invocation is not retried automatically.

## Encrypted local database

Timeline databases are encrypted with SQLCipher 4 and a random 256-bit key stored in the operating system credential store (macOS Keychain, Windows Credential Manager, or Linux Secret Service). Starlog fails closed if the keychain is unavailable; it never writes the key to a plaintext fallback. On headless Linux, configure a usable Secret Service before running `starlog` or `serve`. The keychain entry is associated with the database's absolute path, so moving a database requires its original key to be made available at the new path. Keep the keychain entry with encrypted backups; losing the key makes them unrecoverable.

On first open, an existing plaintext SQLite database is exported to an encrypted temporary database, verified, and installed in place. The old plaintext file is removed after successful verification; interrupted migrations can leave a `.plaintext.bak` file, which the next successful open removes. Filesystem/SSD wear-leveling means deleting the old file cannot guarantee physical erasure. Building the CLI now requires CGO and a C compiler because SQLCipher is bundled in the Go driver.
