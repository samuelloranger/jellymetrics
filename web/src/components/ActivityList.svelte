<script lang="ts">
  import { formatDuration, formatWhen, watchPhrase } from '$lib/format'
  import { posterID } from '$lib/posters'
  import type { ActivityEntry } from '$lib/types'

  let { items }: { items: ActivityEntry[] } = $props()

  // One row per watch. The right-aligned clock is when the watch began
  // ("since …" while it is still going); the far column carries the observed
  // seconds watched in this sitting, or nothing when none were recorded.
  function timeLabel(item: ActivityEntry): string {
    const when = formatWhen(item.occurred_at)
    return item.status === 'in_progress' ? `since ${when}` : when
  }

  function durationLabel(item: ActivityEntry): string | null {
    if (item.duration_seconds === null || item.duration_seconds <= 0) return null
    const watched = formatDuration(item.duration_seconds)
    return item.status === 'in_progress' ? `${watched} in` : watched
  }
</script>

{#if items.length === 0}
  <p class="text-[13px] text-muted">No watches in this window yet.</p>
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
            <span class="whitespace-nowrap">{watchPhrase(item)}</span>
            <span class="ml-auto shrink-0 tabular">{timeLabel(item)}</span>
          </p>
        </div>

        <span class="text-right text-[12px] text-muted tabular">
          {#if durationLabel(item) !== null}
            {durationLabel(item)}
          {:else}
            <span aria-hidden="true">—</span>
            <span class="sr-only">watch time not recorded</span>
          {/if}
        </span>
      </li>
    {/each}
  </ul>
{/if}
