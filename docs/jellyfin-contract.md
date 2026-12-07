# Jellyfin 12.4.0 contract

Verified against the server's captured OpenAPI document.

## Auth

Send `Authorization: MediaBrowser Token="<api-key>"` on every request. The key is
admin-scoped and stays server-side.

## Activity history

`GET /System/ActivityLog/Entries`

Query parameters:

- `startIndex`, `limit`
- `minDate`, `maxDate` (RFC3339 date-time)
- `hasUserId`, `type`, `itemId`, `username`
- `sortBy`, `sortOrder`

Response: `ActivityLogEntryQueryResult` with `Items`, `StartIndex`,
`TotalRecordCount`.

`ActivityLogEntry` fields:

- `Id` — int64
- `Date` — date-time
- `Type` — string
- `ItemId` — nullable string
- `UserId` — UUID
- `Name`, `Overview`, `ShortOverview` — localized display text; do not parse
- `Severity`, `UserPrimaryImageTag`

Use the numeric `Id` for a stable source key. Keep playback start and stop rows
separate; never infer duration by pairing them.

Real 12.4 servers log playback as `VideoPlayback` (start) and
`VideoPlaybackStopped` (stop). `SessionStarted`, `SessionEnded`,
`Authentication*` and plugin maintenance rows are not plays. The importer
canonicalises the two video types to `playback.start`/`playback.stop`; the
store also accepts the raw spellings so already-imported rows keep counting.

## Live sessions

`GET /Sessions`

`SessionInfoDto` fields used by JellyMetrics:

- `Id`, `UserId`, `UserName`, `DeviceId`, `DeviceName`, `Client`,
  `ApplicationVersion`, `DeviceType`, `IsActive`
- `NowPlayingItem` — nullable `BaseItemDto`
- `PlayState` — nullable `PlayerStateInfo`
- `LastActivityDate`, `LastPlaybackCheckIn`

`PlayerStateInfo` fields used:

- `PositionTicks`
- `IsPaused`
- `PlayMethod`
- `MediaSourceId`
- `CanSeek`

Credit observed time only when the session is active, has a now-playing item,
is not paused, and the playback position advanced between valid consecutive
samples.

## Catalog

- `GET /Items/Counts`
- `GET /Items` with `Fields=MediaSources,MediaStreams,Path,Genres,DateCreated`
  and `userId=<id>`. The user scope is required: without it Jellyfin 12
  answers with a partial library (341 of 827 movies here, plus BoxSets it was
  told to exclude), so the sync always lists as an administrator with every
  folder enabled.
- `BaseItemDto` carries `Id`, `Name`, `Type`, `Container`, `RunTimeTicks`,
  `MediaSources`, `MediaStreams`, `Path`, `Genres`, `DateCreated`, and user data.

Quality facts come from the first video stream's `Width`, `Height`, `BitRate`,
`Codec`, and the media source `Container`/`Bitrate`. Missing values remain
unknown.

## Images

- `GET /Items/{itemId}/Images/Primary?maxWidth=<n>`
- `GET /Users/{userId}/Images/Primary`

Fetch server-side with the API key and proxy through the Go API. Never expose
the key to the browser.
