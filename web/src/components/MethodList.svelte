<script lang="ts">
  import { formatCount, formatPercent, formatWatchTime, methodLabel } from '$lib/format'
  import type { PlayMethod } from '$lib/types'

  type MethodRow = {
    method: PlayMethod
    sessions: number
    observed_watch_seconds: number
    share_percent?: number
  }

  let {
    methods,
    showWatchTime = true,
    empty = 'No observed playback methods in this range.',
  }: { methods: MethodRow[]; showWatchTime?: boolean; empty?: string } = $props()
</script>

{#if methods.length === 0}
  <p class="text-[13px] text-muted">{empty}</p>
{:else}
  <ul class="grid gap-3">
    {#each methods as row, index (row.method)}
      <li>
        <div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
          <span class="text-[14px] font-medium text-ink">{methodLabel(row.method)}</span>
          <span class="shrink-0 text-[12px] text-muted tabular">
            {formatCount(row.sessions)}
            {row.sessions === 1 ? 'session' : 'sessions'}
            {#if showWatchTime}
              · {formatWatchTime(row.observed_watch_seconds)}
            {/if}
            {#if row.share_percent !== undefined}
              · {formatPercent(row.share_percent)}
            {/if}
          </span>
        </div>
        {#if row.share_percent !== undefined}
          <div class="mt-1.5 h-[5px] overflow-hidden rounded-full bg-raised" aria-hidden="true">
            <div
              class="bar-fill h-full rounded-full bg-accent"
              style={`width: ${Math.max(
                row.share_percent > 0 ? 4 : 0,
                Math.min(100, Math.round(row.share_percent)),
              )}%; --i: ${index}`}
            ></div>
          </div>
        {/if}
      </li>
    {/each}
  </ul>
{/if}
