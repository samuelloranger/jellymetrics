<script lang="ts">
  import { formatWatchTime, methodLabel } from '$lib/format'
  import { posterID } from '$lib/posters'
  import type { LiveSession } from '$lib/types'

  let { sessions }: { sessions: LiveSession[] } = $props()

  // Percentage played, or null when Jellyfin has no runtime for the item.
  function progress(session: LiveSession): number | null {
    if (!session.runtime_seconds || session.runtime_seconds <= 0) return null
    const percent = (session.position_seconds / session.runtime_seconds) * 100
    return Math.min(100, Math.max(0, percent))
  }

  function remaining(session: LiveSession): string {
    if (session.paused) return 'Paused'
    if (!session.runtime_seconds) return formatWatchTime(session.position_seconds)
    const left = session.runtime_seconds - session.position_seconds
    if (left <= 0) return 'Finishing'
    return `${formatWatchTime(left)} left`
  }

  function episodeCode(session: LiveSession): string {
    if (session.season_number === null || session.episode_number === null) return ''
    return `S${session.season_number}E${session.episode_number}`
  }

  function where(session: LiveSession): string {
    return session.device_name || session.client_name || 'Unknown device'
  }
</script>

{#if sessions.length > 0}
  <ul class="grid">
    {#each sessions as session (session.session_key)}
      <li
        class="grid grid-cols-[42px_minmax(0,1fr)_auto] items-center gap-[13px] border-t border-rule py-3 first:border-t-0 first:pt-0 last:pb-0"
      >
        <span
          class="relative grid h-14 w-[42px] shrink-0 place-items-center overflow-hidden rounded-[7px] bg-raised text-[13px] font-semibold text-muted"
          aria-hidden="true"
        >
          {session.item_name.slice(0, 1).toUpperCase()}
          <img
            src={`/api/v1/images/item/${encodeURIComponent(posterID(session))}/primary?maxWidth=480`}
            alt=""
            loading="lazy"
            decoding="async"
            class="absolute inset-0 size-full object-cover"
            onerror={(event) => {
              const image = event.currentTarget as HTMLImageElement
              image.style.display = 'none'
            }}
          />
        </span>

        <div class="min-w-0">
          <p class="truncate text-[14px] font-medium text-ink">{session.item_name}</p>
          {#if session.series_name}
            <p class="truncate text-[12px] text-muted">
              {session.series_name}{#if episodeCode(session)} · {episodeCode(session)}{/if}
            </p>
          {/if}
          {#if progress(session) !== null}
            <div class="mt-2 h-1 overflow-hidden rounded-full bg-rule">
              <div class="h-full rounded-full bg-accent" style={`width: ${progress(session)}%`}></div>
            </div>
          {/if}
          <p class="mt-1.5 flex flex-wrap items-baseline gap-x-2 text-[11px] text-faint">
            <span class="whitespace-nowrap">
              {session.user_name} · {where(session)} · {methodLabel(session.play_method)}
            </span>
          </p>
        </div>

        <span class="text-right text-[12px] text-muted tabular">{remaining(session)}</span>
      </li>
    {/each}
  </ul>
{/if}
