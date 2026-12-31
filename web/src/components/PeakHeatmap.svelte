<script lang="ts">
  import { WEEKDAYS, formatCount, hourLabel, weekdayLong } from '$lib/format'
  import type { PeakHourCell } from '$lib/types'

  let {
    cells,
    peak,
    timezone,
  }: { cells: PeakHourCell[]; peak: PeakHourCell | null; timezone: string } = $props()

  const counts = $derived.by(() => {
    const grid = Array.from({ length: 7 }, () => Array.from({ length: 24 }, () => 0))
    for (const cell of cells) {
      if (cell.weekday >= 1 && cell.weekday <= 7 && cell.hour >= 0 && cell.hour <= 23) {
        const row = grid[cell.weekday - 1]
        if (row) row[cell.hour] = cell.count
      }
    }
    return grid
  })

  const max = $derived(Math.max(0, ...cells.map((cell) => cell.count)))

  const nonZeroRows = $derived(
    WEEKDAYS.map((label, index) => {
      const row = counts[index] ?? []
      const hours = row
        .map((count, hour) => ({ hour, count }))
        .filter((entry) => entry.count > 0)
        .map((entry) => `${hourLabel(entry.hour)} (${formatCount(entry.count)})`)
      return { label, hours }
    }).filter((row) => row.hours.length > 0),
  )

  function shade(count: number): string {
    if (count <= 0) return 'var(--raised)'
    const percent = Math.round(18 + (count / max) * 82)
    return `color-mix(in oklab, var(--accent) ${percent}%, var(--surface))`
  }

  const summary = $derived(
    peak && peak.count > 0
      ? `Peak: ${weekdayLong(peak.weekday)} at ${hourLabel(peak.hour)}, ${formatCount(peak.count)} ${
          peak.count === 1 ? 'playback start' : 'playback starts'
        }. Times shown in ${timezone}.`
      : 'No playback starts in this range yet.',
  )
</script>

<figure class="m-0">
  <div class="-mx-1 overflow-x-auto overscroll-x-contain px-1 pb-1">
    <div
      class="min-w-[336px] sm:min-w-[520px]"
      role="img"
      aria-label={`Playback starts by weekday and hour. ${summary}`}
    >
      <div
        class="grid gap-1"
        style="grid-template-columns: 2.25rem repeat(24, minmax(0, 1fr));"
        aria-hidden="true"
      >
        <span></span>
        {#each Array.from({ length: 24 }, (_, hour) => hour) as hour (hour)}
          <span class="text-center text-[10px] leading-4 text-faint tabular">
            {hour % 6 === 0 ? String(hour).padStart(2, '0') : ''}
          </span>
        {/each}

        {#each counts as row, weekdayIndex (weekdayIndex)}
          <span class="pr-1 text-right text-[11px] leading-4 text-faint">
            {WEEKDAYS[weekdayIndex]}
          </span>
          {#each row as count, hour (hour)}
            <span
              class="heat-cell aspect-square rounded-[3px]"
              style={`--d: ${weekdayIndex}; background-color: ${shade(count)};`}
              title={`${weekdayLong(weekdayIndex + 1)} ${hourLabel(hour)}: ${formatCount(count)}`}
            ></span>
          {/each}
        {/each}
      </div>
    </div>
  </div>

  {#if nonZeroRows.length > 0}
    <details class="mt-2 text-[12px] text-faint">
      <summary class="min-h-11 cursor-pointer py-3">Hourly totals as text</summary>
      <ul class="space-y-1 pb-1">
        {#each nonZeroRows as row (row.label)}
          <li><span class="text-muted">{row.label}:</span> {row.hours.join(', ')}</li>
        {/each}
      </ul>
    </details>
  {/if}

  <figcaption class="mt-3 text-[13px] leading-relaxed text-muted">{summary}</figcaption>
</figure>
