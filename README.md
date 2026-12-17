# Starlog

Standalone Go repository for the Starlog CLI. Install Go with:

```sh
go install github.com/codyconfer/starlog@latest
```

Releases are versioned with [Release Please](https://github.com/googleapis/release-please). Conventional commits to `main` create or update a release PR; merge it to publish a `vX.Y.Z` tag usable by `go install`. From the Actions tab, manually run **Release Please** with `create-pr` to create/update that PR, or choose `publish` to release directly without a PR. CI checks every pull request commit against [Conventional Commits](https://www.conventionalcommits.org/) and runs Go formatting, lint, tests, vet, and vulnerability checks. Use `feat:` for a minor release and `fix:` for a patch; breaking changes trigger a major release.

## Build and test

```sh
go test ./...
go vet ./...
go build ./cmd/starlog ./cmd/serve
```

## Filter the timeline

In the CLI, press `/` and enter `pr:timeline` to find pull requests containing `timeline`, or `pr:` to show all pull requests. Prefixes and search text are case-insensitive. Connectors choose a keyword per item type (`pr`, `issue`, `event`, `task`, or `note` for the built-in items). Plain text searches across all types. Open `/` again to add a filter; items must match every submitted filter.

Entries stored before keywords were added need to be refreshed or pulled again before they match a keyword filter.

## Comment on timeline items

In the timeline, press `c` to add a comment to the selected item. Press `e` to manage its comments: use the arrow keys to select, Enter to edit, `d` to delete, and Esc to close. Comments are stored locally and exchanged with the bidirectional `starlog replicate -changes` sync, like tags. A concurrent edit resolves by event timestamp, then replica ID and sequence.

## Configure Starlog

Run `starlog config` to open the config file in the editor named by `EDITOR`. If the file does not exist, Starlog creates it first. Run `starlog config --clear` to overwrite the active config file with default (empty) settings; this does not remove credentials from the OS keychain. Set `STARLOG_CONFIG` to choose a non-default config file. `EDITOR` is invoked directly (without a shell); you may include arguments separated by spaces.

## Connect services

Run `starlog connect` for an interactive connector setup, or choose one directly with `starlog connect github`, `starlog connect google-tasks`, `starlog connect google-calendar`, or `starlog connect slack` or `starlog connect gcx`. Grafana uses the Grafana CLI: install `gcx` and authenticate with `gcx login`; Starlog syncs alert instances and IRM incidents. Optional `grafana_alert_args` and `grafana_incident_args` arrays in config pass supported gcx filters (for example `--state firing`, or `--severity critical`) to their respective list commands. GitHub uses the GitHub CLI: install `gh` and run `gh auth login`; Starlog uses that same `gh` login when the server starts. Google Tasks prompts for a list ID and guides you through OAuth with the `https://www.googleapis.com/auth/tasks` scope. Google Calendar prompts for a calendar ID (or `primary`) and guides you through OAuth with the `https://www.googleapis.com/auth/calendar.events.readonly` scope. For both, create a Google OAuth client, register `http://localhost:8766/google/oauth/callback` as an authorized redirect URI, and enter its Client ID and hidden Client Secret when prompted. Starlog stores refresh credentials in the OS keychain and refreshes access tokens automatically. Slack guides you through OAuth installation for an app with the `lists:read` and `lists:write` bot scopes; Slack Lists require a paid workspace. Create a Slack app, add those bot scopes, and register `http://localhost:8765/slack/oauth/callback` as a redirect URL. `starlog connect slack` asks for the app Client ID and hidden Client Secret, opens Slack authorization in a browser, and stores the resulting bot token in the OS keychain. Workspace app-approval policies still apply. Grant the installed app access to the List. Connector settings are saved in the Starlog config, and the server must run as the same OS user to access its keychain credentials. Slack List tasks appear as `TASK` timeline items; completing a task updates its To-do mode Completed field.

## Register client devices

Run `starlog register [-name device-name] [-ca root.pem] https://server-host:port` on the client. The client displays an 8-character code; the server console displays the same code and device name. Verify they match, then type the code into the server console to approve. The client waits for approval and saves its unique bearer credential in its Starlog config (file permissions are restricted to the current user). Cancel with Ctrl-C and retry if the code expires after five minutes.

The CLI registration command connects over HTTP/3, so start `serve -quic` with a TLS certificate and key; registered credentials then work for QUIC replication. The same registration API is also exposed on `serve -http` for HTTP clients, but that listener is plain HTTP and should only be exposed through a trusted TLS reverse proxy. Do not expose the development HTTP listener directly to an untrusted network. Server-side credential hashes are stored in `device_tokens.json` under the Starlog user config directory. Existing static `token` configurations remain accepted as bootstrap credentials. `STARLOG_CONFIG` selects the client's config when registering.

## Replicate a timeline over QUIC

For manual/shared-token setups, set the same `token` in the server and client JSON configs. Registered clients use their generated device credential as the client `token`. Use `STARLOG_CONFIG` to select separate configs and set a different `database_path` for each when testing on one machine. From the repository root:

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

For Google Tasks, enable the Google Tasks API and run `starlog connect google-tasks` as the same OS user that runs the server; this saves the list ID to config and refresh credentials to the OS keychain. Alternatively, set `google_tasks_list_id` in the server config and `STARLOG_GOOGLE_TASKS_ACCESS_TOKEN` in the server environment to use a manually managed access token. Clients never need the Google credential.

```sh
# Use the exact item ID from a replicated timeline snapshot.
go run ./cmd/starlog actions list -ca root.pem https://127.0.0.1:8766
go run ./cmd/starlog actions invoke -ca root.pem https://127.0.0.1:8766 google-tasks complete "$item_id"
```

Completion updates Google Tasks. Replicated snapshots reflect the new status after the next successful server sync; set `sync_interval_seconds` for periodic updates. The server imports tasks updated within its sync window (currently two days back). If the client reports an unknown outcome, check the task in Google before trying again; invocation is not retried automatically.

## Encrypted local database

Timeline databases are encrypted with SQLCipher 4 and a random 256-bit key stored in the operating system credential store (macOS Keychain, Windows Credential Manager, or Linux Secret Service). Starlog fails closed if the keychain is unavailable; it never writes the key to a plaintext fallback. On headless Linux, configure a usable Secret Service before running `starlog` or `serve`. The keychain entry is associated with the database's absolute path, so moving a database requires its original key to be made available at the new path. Keep the keychain entry with encrypted backups; losing the key makes them unrecoverable.

On first open, an existing plaintext SQLite database is exported to an encrypted temporary database, verified, and installed in place. The old plaintext file is removed after successful verification; interrupted migrations can leave a `.plaintext.bak` file, which the next successful open removes. Filesystem/SSD wear-leveling means deleting the old file cannot guarantee physical erasure. Building the CLI now requires CGO and a C compiler because SQLCipher is bundled in the Go driver.
