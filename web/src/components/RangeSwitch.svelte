<script lang="ts">
  import { isValidCustom, presetSelection, sameSelection } from '$lib/range'
  import type { Range, RangeSelection } from '$lib/types'

  let { value, onchange }: { value: RangeSelection; onchange: (selection: RangeSelection) => void } =
    $props()

  const options: Array<{ value: Range; label: string }> = [
    { value: '7d', label: '7 days' },
    { value: '30d', label: '30 days' },
    { value: '90d', label: '90 days' },
    { value: '12m', label: '12 mo' },
    { value: 'all', label: 'All time' },
  ]

  // Draft custom dates live here until Apply; they seed from the active
  // custom selection, else default to the trailing 30 days.
  // Local YYYY-MM-DD from local components: toISOString() is UTC and would
  // seed tomorrow's date in the evening behind UTC.
  function localDay(date: Date): string {
    const month = String(date.getMonth() + 1).padStart(2, '0')
    const day = String(date.getDate()).padStart(2, '0')
    return `${date.getFullYear()}-${month}-${day}`
  }
  function daysAgo(days: number): string {
    const date = new Date()
    date.setDate(date.getDate() - days)
    return localDay(date)
  }
  function today(): string {
    return localDay(new Date())
  }

  let customOpen = $state(false)
  let draftFrom = $state('')
  let draftTo = $state('')

  $effect(() => {
    if (value.kind === 'custom') {
      customOpen = true
      draftFrom = value.from
      draftTo = value.to
    }
  })

  function choosePreset(range: Range): void {
    const next = presetSelection(range)
    customOpen = false
    if (!sameSelection(next, value)) onchange(next)
  }

  function toggleCustom(): void {
    if (value.kind === 'custom') {
      customOpen = !customOpen
      return
    }
    draftFrom = draftFrom || daysAgo(30)
    draftTo = draftTo || today()
    customOpen = true
  }

  function applyCustom(): void {
    if (!isValidCustom(draftFrom, draftTo)) return
    const next: RangeSelection = { kind: 'custom', from: draftFrom, to: draftTo }
    if (!sameSelection(next, value)) onchange(next)
  }

  const customActive = $derived(value.kind === 'custom')
  const customValid = $derived(isValidCustom(draftFrom, draftTo))
  const buttonClass = (active: boolean) =>
    active ? 'bg-base-content text-base-100 font-semibold' : 'text-muted'
</script>

<div class="flex flex-wrap items-center gap-2">
  <div
    class="inline-flex w-full items-center gap-0.5 rounded-full bg-surface p-1 md:w-auto"
    role="group"
    aria-label="Time period"
  >
    {#each options as option (option.value)}
      <button
        type="button"
        class="min-h-11 flex-1 rounded-full px-3 text-[13px] whitespace-nowrap transition-colors md:min-h-8 md:flex-none"
        class:bg-base-content={value.kind === 'preset' && value.range === option.value}
        class:text-base-100={value.kind === 'preset' && value.range === option.value}
        class:font-semibold={value.kind === 'preset' && value.range === option.value}
        class:text-muted={value.kind === 'preset' && value.range !== option.value}
        aria-pressed={value.kind === 'preset' && value.range === option.value}
        onclick={() => choosePreset(option.value)}
      >
        {option.label}
      </button>
    {/each}
    <button
      type="button"
      class={`min-h-11 flex-1 rounded-full px-3 text-[13px] transition-colors md:min-h-8 md:flex-none ${buttonClass(customActive)}`}
      aria-pressed={customActive}
      aria-expanded={customOpen}
      onclick={toggleCustom}
    >
      Custom
    </button>
  </div>

  {#if customOpen}
    <form
      class="flex w-full flex-wrap items-end gap-2 md:w-auto"
      onsubmit={(event) => {
        event.preventDefault()
        applyCustom()
      }}
    >
      <label class="grid gap-1 text-[11px] text-faint">
        From
        <input
          type="date"
          bind:value={draftFrom}
          class="min-h-11 rounded-xl border border-rule bg-surface px-3 text-[13px] text-ink md:min-h-9"
        />
      </label>
      <label class="grid gap-1 text-[11px] text-faint">
        To
        <input
          type="date"
          bind:value={draftTo}
          class="min-h-11 rounded-xl border border-rule bg-surface px-3 text-[13px] text-ink md:min-h-9"
        />
      </label>
      <button
        type="submit"
        class="min-h-11 rounded-full bg-base-content px-4 text-[13px] font-semibold text-base-100 disabled:opacity-50 md:min-h-9"
        disabled={!customValid}
      >
        Apply
      </button>
    </form>
  {/if}
</div>
