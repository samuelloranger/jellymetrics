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

CI publishes the container to GitHub Container Registry. Public-repo CI keeps
Actions usage lean: pull requests run the Go and frontend gates plus a
single-arch no-push container build once (`ci.yml`; docs-only changes skip it),
merges to `main` run no duplicate CI, and only a `v*` tag publishes the
multi-arch image (`image.yml`): `1.2.3`, `1.2`, `:latest`, and `:sha-<commit>`.
`workflow_dispatch` on a branch publishes a branch and `:sha-<commit>` tag for
testing without moving `latest`. `latest` tracks the newest release, not the
tip of `main`, so pin a version tag when you want to control the upgrade.
Images are multi-arch (`linux/amd64`, `linux/arm64`). Deploy by selecting the
GHCR image (a pinned tag is fine), pulling it, and starting without a local
build, keeping the same `/data` volume:

```sh
export JELLYMETRICS_IMAGE=ghcr.io/samuelloranger/jellymetrics:latest
docker compose pull
docker compose up -d --no-build
```

If the GHCR package is private, a host that pulls it needs a GitHub token with
`read:packages`:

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

1. Start the container with a persistent `/data` volume: `docker compose up -d`
   after the build/prebuilt steps above.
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
startup. Take a backup first, then pull and start the new tag without a build:

```sh
export JELLYMETRICS_IMAGE=ghcr.io/samuelloranger/jellymetrics:latest
docker compose pull
docker compose up -d --no-build
```

When the repository has `DEPLOYER_WEBHOOK_URL` set, publishing a `v*` tag also
calls that deploy webhook; a compose host tracking `:latest` can then pull the
release without a manual pull. Verify setup remains complete, history coverage
is unchanged, and the frontend service worker offers the update.

If a release workflow cannot start on GitHub (account/service limit), a tag run
fails in seconds with no runner or steps. Either wait for the limit to reset or
build the image locally on the deploy host, tag it
`ghcr.io/samuelloranger/jellymetrics:latest` (this only updates the local tag,
leaving GHCR untouched), back up `/data`, and run:

```sh
JELLYMETRICS_IMAGE=ghcr.io/samuelloranger/jellymetrics:latest \
  docker compose up -d --force-recreate --pull never
```

Push the release tag when Actions can run again so CI rebuilds and publishes
the multi-arch image. If the tag run already exists and failed, rerun that
Image run (`gh run rerun <run-id>`) — re-pushing an existing tag fires nothing.
