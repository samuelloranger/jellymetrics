# Deployment

## Production shape

One distroless container runs the static Go server, embedded Svelte assets, and
all in-process jobs. SQLite, configuration, the Jellyfin API key, setup state,
import checkpoints, and backups live on one persistent `/data` volume.

Run exactly one app replica. The scheduler assumes a single writer; horizontal
replication is not supported in v1.

## Image

`docker build .` produces the only artifact: a distroless `static-debian12`
image with the frontend compiled into the binary, running as `nonroot`. The
root filesystem is read-only apart from `/data` (owned by `nonroot`) and `/tmp`
(`compose.yaml` mounts a tmpfs there). The binary is its own health probe:

```sh
docker compose run --rm jellymetrics healthcheck
```

Build with `make image VERSION=1.0.0`; the version is printed in the startup log
line (`"version"`), and `/healthz` stays the contract's `{"status":"ok"}`.

CI publishes the container to GitHub Container Registry. Pushes to `main`
produce `ghcr.io/samuelloranger/jellymetrics:main` and a `:sha-<commit>` tag; a
`v*` tag adds `1.2.3`, `1.2`, `:latest`, and a `:sha-<commit>` tag. `latest`
tracks the newest release, not the tip of `main`, so pin a version tag when you
want to control the upgrade. Images are multi-arch (`linux/amd64`,
`linux/arm64`). Deploy by pulling the tag and keeping the same `/data` volume:

```sh
docker pull ghcr.io/samuelloranger/jellymetrics:latest
docker compose up -d
```

The GHCR package is private with the repository. A host that pulls it needs a
GitHub token with `read:packages`:

```sh
echo "$GHCR_TOKEN" | docker login ghcr.io -u <github-user> --password-stdin
```

## Network and trust boundary

- Bind the app to the LAN, Tailscale, or a private reverse proxy only.
- Do not expose the port directly to the public internet.
- Terminate HTTPS at the reverse proxy or Tailscale so PWA installation works.
- The app has no login after setup. Network isolation is the access control.
- CORS is disabled. Host and Origin checks protect state-changing requests.

## First setup

1. Start the container with a persistent `/data` volume.
2. Generate the one-time bootstrap code with the binary command:
   `docker compose run --rm jellymetrics setup-code`.
3. Open `https://<private-host>/setup`.
4. Enter the bootstrap code, Jellyfin URL, Jellyfin API key, and IANA timezone.
5. Submit once. The server imports the existing Jellyfin activity log
   immediately, then starts live session sampling.

Import the activity log before Jellyfin's retention cleanup removes it. After
import, JellyMetrics' SQLite database is the durable history.

## Health and readiness

- `GET /healthz` is the binary/container healthcheck.
- `GET /readyz` reports dependency checks for operational visibility.
- Logs are structured JSON on stdout/stderr. Never log API keys, bootstrap
  codes, or secret file contents.

## Backup

Back up the whole `/data` directory, not only `app.db`:

- `app.db` plus any WAL/SHM files if the database is copied live.
- `secrets.json`.
- Configuration and setup state.
- `backups/`.

The app also creates weekly SQLite online backups with `VACUUM INTO` and retains
four. A backup is verified only after a restore into a fresh `/data` directory.

## Restore

1. Stop the app.
2. Restore the complete `/data` directory with file permissions intact.
3. Confirm `secrets.json` is mode 0600.
4. Start the app and check `/readyz`, history status, and freshness timestamps.
5. Confirm the next activity poll and session sample complete successfully.

## Updating

Deploy the new image with the same `/data` volume. Embedded migrations run at
startup. When the repository has `DEPLOYER_WEBHOOK_URL` set, publishing a `v*`
tag also triggers the Arcane redeploy; the homelab compose project tracks
`:latest`, so a release lands without a manual pull. Take a backup first, then
verify setup remains complete, history coverage is unchanged, and the frontend
service worker offers the update.
