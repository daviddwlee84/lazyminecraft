# lazyminecraft

A terminal console and scriptable CLI for small, on-demand Java and Bedrock servers. Point it at Linux hosts you own, or plan a dedicated Azure VM. Start a session, inspect backups, and stop with a verified snapshot before releasing compute. No panel database or always-on controller.

**Experimental.** Test a disposable copy before trusting a family world. A Bedrock deployment on Azure was tested with an iPad, remote logs and an encrypted Blob archive. Rehearse recovery in your own subscription. This is not the Java sleep proxy [lazymc](https://github.com/timvisee/lazymc), a protocol bridge or a world converter. Not an official Minecraft product.

## Build or update

On Linux or macOS with Go 1.26.5+, run `go install github.com/daviddwlee84/lazyminecraft/cmd/lazyminecraft@v0.1.2` for this release, or use `@latest` for the latest tagged version. Alternatively, download the matching Linux or macOS archive from [Releases](https://github.com/daviddwlee84/lazyminecraft/releases), verify it against `SHA256SUMS`, extract it and put the executable on PATH. Run `lazyminecraft --version` to confirm. `lazyminecraft upgrade --check` checks the latest release via `gh`. Upgrades are manual: repeat your original installation method and check `command -v lazyminecraft` to avoid shadowed binaries. The CLI cannot infer ownership of a copied binary and will not overwrite it. For a repeatable build, check out a reviewed commit and run `go install ./cmd/lazyminecraft`. Updating the CLI does not upgrade a game or restart a server. Review template changes before deploying again.

The **host** needs Linux, Python 3.12+, Docker Engine with Compose v2+, a user systemd session with lingering enabled, and [restic](https://restic.readthedocs.io/) 0.18.1+ on the regular system PATH. Use an account with Docker access, not an untrusted shared host. The Azure template provisions these dependencies. For SSH, configure a native OpenSSH alias, verify its host key, and test `ssh -oBatchMode=yes ALIAS true`. The CLI does not discover or probe unregistered hosts.

## First server

Use the [example TOML](examples/config.toml) for SSH/Azure, or register a local Linux test server. Review the [Minecraft EULA](https://www.minecraft.net/eula) first. Substitute your own player names and a game version available from the vendor. Some older Bedrock build URLs return 404; the tool does not silently upgrade your world.

```sh
# On the host: choose a new path. Preserve the password separately, outside this VM.
mkdir -p "$HOME/mc"
(umask 077; set -C; openssl rand -hex 32 > "$HOME/mc/demo.password")

lazyminecraft servers add demo --host local --dir "$HOME/mc/demo" \
  --edition java --version 1.21.4 --players ExamplePlayer --accept-eula --yes
lazyminecraft servers list
lazyminecraft deploy demo --dry-run
# Choose ONE: deploy for a fresh world, OR import a copy before the first deploy.
lazyminecraft deploy demo --yes
lazyminecraft status demo
lazyminecraft backup list demo --json
lazyminecraft stop demo --yes
lazyminecraft start demo --yes
```

For Java Fabric use `--fabric` (no automatic mod installation). For Bedrock use e.g. `--edition bedrock --version 1.26.71.1`. See [world import](docs/import.md) for stopped server copies, Java saves, iPad folders, `.mcworld`, split ZIP and GitHub Release assets. Import and restore perform a private boot and stop; use `start` to allow connections after reviewing the copy. Do not change the deployment identity in place; choose a new ID and empty directory for a different version or world.

Bare `lazyminecraft` opens the TUI in a terminal: arrows or `j/k` select, `/` filters, Enter opens actions, `?` shows bindings. Use `1`–`7`, `[` / `]` or click a tab to switch views. The dashboard covers status, deploy, start, stop, snapshots and Azure estimates. Registration, import, restore, migration and billable provisioning are explicit CLI commands. Mutations require a review in the TUI or `--yes` in the CLI. `--dry-run` previews the target without running remote checks; it is not proof of reachability. `--json` keeps diagnostics off stdout. After an interruption, recheck the host; cancellation is not rollback.

Configuration precedence: `--config PATH`, `LAZYMINECRAFT_CONFIG`, `$XDG_CONFIG_HOME/lazyminecraft/config.toml` (default `~/.config/lazyminecraft/config.toml`). Operation markers live in `$XDG_STATE_HOME/lazyminecraft` (default `~/.local/state/lazyminecraft`). Use absolute paths without spaces. Do not put secrets in TOML. Each server needs an isolated directory, repository and Compose project ID. All IDs on a given Docker host must be unique, even across registries.

Local games bind loopback. SSH games publish to the host network, so restrict access **before** deployment. Only the game port is published; the game console stays in the Compose network. Java uses TCP 25565. Bedrock uses UDP 19132 plus TCP signaling on 1.26.50+; specify the advertised IPv4 address with `public_ip` for a non-Azure SSH server behind NAT. Forward both protocols for current Bedrock. See [NetherNet notes](https://github.com/itzg/docker-minecraft-bedrock-server#nethernet); a successful local ping cannot prove a client can join. `--port` changes the published port on non-Azure hosts.

## Azure, manually on demand

Read [the Azure setup and cost checklist](docs/azure.md) **before applying**. Start with a new resource group, a dedicated VM and a private Blob container. Edit the example, review the allowlist, set `accept_eula = true` only if you agree, then run:

```sh
lazyminecraft azure plan family --concurrent 5 --hours 60 --world-gib 4
lazyminecraft azure apply family --dry-run
# Billable. Repeat the same sizing flags used to plan.
lazyminecraft azure apply family --concurrent 5 --hours 60 --world-gib 4 --yes
# Set up SSH and provision the password as described in docs/azure.md.
lazyminecraft world inspect ./family.mcworld
lazyminecraft world import family ./family.mcworld --yes
lazyminecraft start family --yes
# When everyone has left:
lazyminecraft stop family --yes
```

`stop` on Azure requires a fresh full snapshot receipt and checks `PowerState/deallocated`. A failed step can leave the VM **billable**. No idle shutdown, automatic deletion or external wake proxy. A deallocated VM cannot serve SSH queries; use restic with independent storage access for offline recovery.

## Dashboard tabs

The first five tabs are available since v0.1.1. Settings and the administration shortcuts require v0.1.2 or later.

| View | Controls |
| --- | --- |
| 1 Overview | Enter opens server actions. Tab switches between servers and details. |
| 2 Logs | Follow the latest 120 lines, refreshed every 4 seconds. Space pauses/resumes. `b` switches game and backup logs. Use CLI `logs -f` for a continuous stream. |
| 3 Players | Online count and available names from Bedrock console or Java RCON, refreshed every 20 seconds while visible. Not the allowlist. |
| 4 Allowlist | Bedrock: `a` enters a Gamertag; arrows or `j/k` select and `d` proposes removal. Review the target, then `y` applies or Esc cancels. |
| 5 Cost | Azure subscription forecast, cached for five minutes. `b` sets a temporary monthly limit in the displayed currency; blank clears. This does not create an Azure budget. |
| 6 Settings | View supported on-disk properties. Press `e` and enter one assignment, e.g. `difficulty=normal`. |
| 7 Backups (development) | `s` changes source; select by arrow keys, then `i` inspect, `v` verify, `d` download, `u` publish or `R` restore. |

`r` refreshes the current view. Failed reads retain the previous data as stale. Tabs only refresh while open. No server upgrade or restart is required.

## Server administration

Use `--dry-run` first. Replace it with `--yes` to apply. In the dashboard enter the request, press Enter, review the exact server and action, and press `y` to submit or Esc to cancel.

- **Players** (`3`): `o` grants operator status and `O` revokes it. Enter one player name, not a selector. Have the player connected first. Operator status is independent of the allowlist and does not enable cheats, give SSH access or expose every dedicated-server setting in the client.
- **Logs** (`2`, game source): `:` opens a single-line game console, not a shell. Java uses RCON; Bedrock shows recent log lines which may include unrelated activity. A successful send is not proof of effect. Review output before retrying. Server commands can affect the entire world. Do not enter secrets. Use the managed stop and backup commands for lifecycle operations.
- **Settings** (`6`): `e` accepts one `key=value` from the displayed subset of `server.properties`. The file is backed up privately on the host and atomically replaced; the game is **not** restarted. Preserve the indicated backup and verify effective settings after the next planned restart. The file is not a live view: a server may rewrite it, and existing worlds, player data and container startup overrides can take precedence. Changing the default gamemode does not necessarily change current players. Enabling cheats or creative mode in Bedrock can permanently disable achievements for a world. Test on a copy first.

```sh
lazyminecraft op family "Player Name" --dry-run
lazyminecraft deop family "Player Name" --dry-run
lazyminecraft command family 'list' --yes
lazyminecraft command family 'say Hello' --dry-run
lazyminecraft config show family
lazyminecraft config set family difficulty=normal --dry-run
```

## Share a game address

```sh
lazyminecraft info family          # preview only, also supports --json
lazyminecraft yank family          # copy the game invitation
lazyminecraft yank family -e       # only host:port
```

In the dashboard, **y** copies an invitation for the selected server and **Y** copies only its endpoint. The existing **c** copies the current view, which may contain private details. Share only the invitation with players. This does not grant access or edit the allowlist.

The invitation uses the configured edition/version and game port. Azure uses the managed public IP resource's DNS name, falling back to IPv4. For SSH, set `share_address = "play.example.org"` on the server table or use its `public_ip`; management aliases are never guessed. `share_address` overrides discovery without changing host settings. A loopback address works only on the same machine. The CLI uses `pbcopy`, `wl-copy` or `xclip`, with OSC 52 for supported terminals. Use `info` if the terminal blocks clipboard access.

Logs highlight timestamps, severity, joins, departures and completed backups. CLI `logs --color auto|always|never` uses plain text in pipes by default. `NO_COLOR` disables automatic coloring. JSON and copied logs exclude terminal color codes.

## Live administration

```sh
lazyminecraft players family                  # v0.1.1 and later
lazyminecraft logs family -n 40
lazyminecraft logs family -f                 # Ctrl+C stops the reader, not the game
lazyminecraft logs family --service backup
lazyminecraft allowlist list family
lazyminecraft allowlist add family "New Player" --dry-run
lazyminecraft allowlist add family "New Player" --yes
lazyminecraft allowlist remove family "New Player" --yes
lazyminecraft azure costs family             # subscription, not just this server
```

Log access uses Docker locally or your verified SSH alias; no logging endpoint is published. Logs can contain player identifiers. Live allowlist editing is Bedrock-only. `players` seeds a new deployment; the host's `data/allowlist.json` is authoritative afterwards. Use the commands, not edits to the registry. Add/remove sends a native command and checks that BDS persisted the result. Removing an entry is not a kick. The last entry is protected. Before editing an older deployment, reconcile its Compose template with the updated CLI during maintenance so the old `ALLOW_LIST_USERS` environment cannot reset changes on restart.

[Cost reporting](docs/costs.md) is read-only. Your optional `--limit` is a scenario in the subscription's billing currency, not a spending cap, remaining credit or shutdown policy.

## Backup and recovery

### Backup Manager (local development build, not v0.1.2)

Run `lazyminecraft-dev` and press **7**. `s` / `S` cycles sources, `j`/`k` or arrows select a row, `r` refreshes. The row identity survives refresh. `Enter` / `i` inspects, `v` verifies, `b` triggers a server archive, `d` downloads the selected archive, `u` publishes a local archive and `R` restores to a different registered server. Check the review screen and press `y` to apply or Esc to cancel. No scheduled uploads to GitHub. The CLI uses the same services:

```sh
lazyminecraft-dev backup catalog family --source server
lazyminecraft-dev backup catalog family --source restic --json
lazyminecraft-dev backup catalog family --source local
lazyminecraft-dev backup create family --yes
# Use the exact REF from the corresponding catalog (not a row number).
lazyminecraft-dev backup inspect family --source local --ref world.20261009-090000.mcworld
lazyminecraft-dev backup verify family --source restic --ref "$SNAPSHOT_ID"
lazyminecraft-dev backup download family --source restic --ref "$SNAPSHOT_ID" -o ./exports
lazyminecraft-dev backup restore family --source server --ref "$REF" --to rehearsal --dry-run
```

- **Server**: readable Bedrockifier archives on the managed host. **Restic**: the server's configured backend (e.g. Azure Blob), accessed via the managed host, not via Azure account keys on your laptop. Both require a reachable host. The old `backup list` still emits restic snapshot metadata. A dash means archive size unknown, not zero.
- **Local**: `~/Downloads/lazyminecraft/ID` and its immediate subdirectories. Files are matched by configured world and edition (`WORLD.YYYYMMDD-HHMMSS.mcworld` or `.zip`). Matching `SHA256SUMS` entries are checked when present. Without a prior digest, CRC and layout verification cannot establish provenance.
- **GitHub**: only matching archives in an explicit private GitHub repository, using authenticated `gh`. Set `LAZYMINECRAFT_RELEASE_REPO=OWNER/REPO` for this process, or `release_repo = "OWNER/REPO"` under `[servers.family]` in a **development-only** config. Older builds reject unknown config keys. The server setting wins. Nothing defaults to the source repo. Uploaded files are **unencrypted** and visible to all readers of that repository. A new non-latest tag is derived from the archive name, with `SHA256SUMS`; duplicate tags, missing visibility and public repos are rejected. Uploads must be smaller than 2 GiB. Downloads require GitHub SHA-256 metadata.

```sh
export LAZYMINECRAFT_RELEASE_REPO=OWNER/REPO
lazyminecraft-dev backup catalog family --source github
lazyminecraft-dev backup upload family --ref "$LOCAL_REF" --dry-run
# For upload and restore replace --dry-run with --yes only after review.
```

Inspection and verification of remote archives may transfer the entire file to temporary storage. Archive restore imports the world only. A full snapshot restores managed settings and potentially executable mods; trust the source and ensure the target can read the source repository using the right credentials. Full verification stages a verified restore on the host, so reserve disk space. Full snapshots are not client downloads. Restore requires an unused target directory, attempts a private test boot, then stops. It does not switch players or delete the source.

### World downloads

```sh
lazyminecraft-dev backup download family
lazyminecraft-dev backup download family --fresh --output-dir ~/Downloads --json
```

Fetch the latest game archive from a reachable registered host, or request a new save-coordinated Bedrockifier backup with `--fresh` while the game and backup containers are running. This does not stop the server. The default destination is `~/Downloads/lazyminecraft/ID/`. A fresh request waits for a new archive, never silently returns the old one. Verify the reported SHA-256 before sharing; the CLI checks size, SHA-256, ZIP CRC and world layout before publishing a private local file without overwriting an existing path. Use a new directory if the name already exists. Filesystems must support hard links. `--dry-run` neither connects nor creates files.

These are unencrypted `.mcworld` or Java `.zip` world copies, not full restic snapshots. They can contain player data. No automatic upload or publication occurs. For an offline host, use the independent restic recovery workflow below.

- [Bedrockifier](https://github.com/Kaiede/Bedrockifier) coordinates live game saves every hour. A systemd user timer checks for a completed archive every five minutes and sends it with selected side files to encrypted restic storage. It retains the latest two local archives after successful publication. Check `systemctl --user status lmc-ID.timer`, `journalctl --user -u lmc-ID.service` and `lazyminecraft status ID`. A local repository beside the world tests recovery but does **not** protect against host failure. Use an independent mount or Blob.
- `stop` requires zero observed players and a normal game exit. It backs up the stopped world, a manifest, level checksum, settings without console secrets, and selected allowlist, moderation, pack and mod files. This is a managed game snapshot, **not** a VM image. Arbitrary plugin data outside these paths is not included. Keep your registry and recovery password separately. Trust the source: full restore can include executable mods. Never edit live world files.
- `backup list ID --json` lists `archive` and `full` snapshots. A publisher run applies 24 hourly, 14 daily and 4 weekly retention per tag group. Test `restic check` and an actual restore regularly. For an `archive` snapshot use restic to restore the archive to a clean temporary directory, then `world inspect` / `world import` it to an unused target.
- Register a **different** destination with the same world name, edition, loader and game version. Its account must read the source repository at the configured path (shared mount or Blob permissions) using a copy of the original password. Keep a separate repository for new snapshots. For a full recovery drill use `lazyminecraft restore NEW --from OLD --snapshot FULL_ID --yes`. The command runs `restic restore --verify`, checks the manifest and level checksum and tests the new copy without publishing game ports.
- To move the active world, use `lazyminecraft migrate OLD --to NEW --dry-run`, then `--yes` instead of `--dry-run`. This stops and retires the source, then tests the copy. Confirm the new connection with `lazyminecraft start NEW --yes`. Keep the source offline. The old VM is still allocated; deallocate manually after verification. To roll back **before new writes**, stop the destination, confirm it cannot accept players, then remove only the `retired` marker in the old deployment and start the old server. After new writes, take a fresh snapshot and migrate back to an empty target instead. Never run both copies as authoritative.

## Development

Run `go test -race ./...`, `go vet ./...`, `go build ./cmd/lazyminecraft` and `bicep build templates/azure/main.bicep --stdout >/dev/null`. For a local smoke test use the first-server sequence with a unique directory, port and ID, verify the timer publishes an archive, then restore into a second empty directory and check a known landmark and player inventory before switching.
