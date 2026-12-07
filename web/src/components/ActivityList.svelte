<script lang="ts">
  import { formatDuration, formatWhen } from '$lib/format'
  import type { ActivityEntry } from '$lib/types'

  let { items, showSource = false }: { items: ActivityEntry[]; showSource?: boolean } = $props()

  // Keeps the event and the media type in one phrase, so "started" never sits on
  // a different line than "episode".
  function eventLabel(item: ActivityEntry): string {
    const verb = item.type === 'playback_start' ? 'started' : 'stopped'
    switch (item.item_type) {
      case 'Episode':
        return `episode ${verb}`
      case 'Movie':
        return `movie ${verb}`
      default:
        return `playback ${verb}`
    }
  }
  // Episodes show the series poster. Jellyfin's episode primary image is a
  // frame from the episode, which reads as a random screenshot next to the
  // show title. Series rows and movies keep their own primary image.
  function posterID(item: ActivityEntry): string {
    return item.item_type === 'Episode' && item.series_id ? item.series_id : item.item_id
  }
</script>

{#if items.length === 0}
  <p class="text-[13px] text-muted">No playback events in this window yet.</p>
{:else}
  <ul class="grid">
    {#each items as item (item.id)}
      <li class="grid grid-cols-[42px_minmax(0,1fr)_auto] items-center gap-[13px] border-t border-rule py-3 first:border-t-0 first:pt-0 last:pb-0">
        <span
          class="relative grid h-14 w-[42px] shrink-0 place-items-center overflow-hidden rounded-[7px] bg-raised text-[13px] font-semibold text-muted"
          aria-hidden="true"
        >
          {item.item_name.slice(0, 1).toUpperCase()}
          <img
            src={`/api/v1/images/item/${encodeURIComponent(posterID(item))}/primary?maxWidth=480`}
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
          <p class="truncate text-[14px] font-medium text-ink">{item.item_name}</p>
          {#if item.series_name}
            <p class="truncate text-[12px] text-muted">{item.series_name}</p>
          {/if}
          <p class="mt-1 flex flex-wrap items-baseline gap-x-2 text-[11px] text-faint">
            <span class="whitespace-nowrap">{item.user_name} · {eventLabel(item)}</span>
            <span class="ml-auto shrink-0 tabular">
              {#if showSource && item.source === 'live'}<span class="text-muted">live · </span>{/if}{formatWhen(
                item.occurred_at,
              )}
            </span>
          </p>
        </div>

        <span class="text-right text-[12px] text-muted tabular">
          {#if item.duration_seconds !== null}
            {formatDuration(item.duration_seconds)}
          {:else}
            <span aria-hidden="true">—</span>
            <span class="sr-only">duration not recorded</span>
          {/if}
        </span>
      </li>
    {/each}
  </ul>
{/if}
