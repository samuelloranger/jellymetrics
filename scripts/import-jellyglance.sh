#!/usr/bin/env bash
# One-time import of JellyGlance's measured playback durations into JellyMetrics.
#
# JellyGlance stored each session's PlaybackDuration in its Postgres database.
# JellyMetrics already has the play counts from the Jellyfin activity log, so
# this import only adds real observed watch time. It is idempotent: sessions are
# keyed `jellyglance:<id>`, so a second run credits nothing.
#
# Usage: ./scripts/import-jellyglance.sh [--dry-run]
#
# Both containers must be running. Override with JM_CONTAINER, PG_CONTAINER or
# GLANCE_ENV if they differ from the homelab defaults.
set -euo pipefail

GLANCE_ENV="${GLANCE_ENV:-$HOME/servers/jellyglance/.env}"
JM_CONTAINER="${JM_CONTAINER:-jellymetrics}"
PG_CONTAINER="${PG_CONTAINER:-postgres}"

if [[ ! -r "$GLANCE_ENV" ]]; then
  echo "JellyGlance env not readable: $GLANCE_ENV" >&2
  exit 1
fi

set -a
# shellcheck disable=SC1090
. "$GLANCE_ENV"
set +a

query=$(cat <<'SQL'
SELECT COALESCE(json_agg(row ORDER BY finished), '[]'::json)
FROM (
  SELECT "ActivityDateInserted" AS finished,
         json_build_object(
           'id', "Id",
           'user_id', "UserId",
           'user_name', "UserName",
           'item_id', "NowPlayingItemId",
           'item_name', "NowPlayingItemName",
           'series_name', COALESCE("SeriesName", ''),
           'duration_seconds', "PlaybackDuration",
           'ended_at', "ActivityDateInserted",
           'play_method', COALESCE("PlayMethod", ''),
           'device_name', COALESCE("DeviceName", ''),
           'client_name', COALESCE("Client", '')
         ) AS row
  FROM jf_playback_activity
) t;
SQL
)

docker exec -e PGPASSWORD="$POSTGRES_PASSWORD" "$PG_CONTAINER" \
  psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d jellyglance -tA -c "$query" \
  | docker exec -i "$JM_CONTAINER" /jellymetrics import-jellyglance --file - "$@"
