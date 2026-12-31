<script lang="ts">
  import { onMount } from 'svelte'
  import { isValidCustom, presetSelection, sameSelection } from '$lib/range'
  import { prefersReducedMotion } from '$lib/motion'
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

  // The active pill is a measured element under the buttons so it slides
  // between tabs instead of popping. On mobile the bar scrolls sideways and
  // keeps the active tab centered.
  let track = $state<HTMLDivElement | null>(null)
  let presetButtons = $state<Array<HTMLButtonElement | undefined>>([])
  let customButton = $state<HTMLButtonElement | null>(null)
  let pill = $state({ left: 0, width: 0, ready: false })

  function activeButton(): HTMLButtonElement | undefined {
    if (customActive) return customButton ?? undefined
    if (value.kind !== 'preset') return undefined
    const index = options.findIndex((option) => option.value === value.range)
    return index >= 0 ? presetButtons[index] : undefined
  }

  function measure(scroll = false): void {
    if (!track) return
    const button = activeButton()
    if (!button) return
    pill = { left: button.offsetLeft, width: button.offsetWidth, ready: true }
    if (scroll && track.scrollWidth > track.clientWidth + 1) {
      const target = button.offsetLeft + button.offsetWidth / 2 - track.clientWidth / 2
      const max = track.scrollWidth - track.clientWidth
      if (typeof track.scrollTo === 'function') {
        track.scrollTo({
          left: Math.max(0, Math.min(max, target)),
          behavior: prefersReducedMotion() ? 'auto' : 'smooth',
        })
      }
    }
  }

  $effect(() => {
    // Re-measure whenever the active selection changes.
    value
    customActive
    measure(true)
  })

  onMount(() => {
    measure()
    const remeasure = () => measure()
    let observer: ResizeObserver | undefined
    if (typeof ResizeObserver === 'function' && track) {
      observer = new ResizeObserver(remeasure)
      observer.observe(track)
    }
    window.addEventListener('resize', remeasure)
    if ('fonts' in document) void document.fonts.ready.then(remeasure)
    return () => {
      observer?.disconnect()
      window.removeEventListener('resize', remeasure)
    }
  })
</script>

<div class="flex w-full min-w-0 flex-wrap items-center gap-2 md:w-auto">
  <div
    class="w-full min-w-0 rounded-full bg-surface p-1 md:inline-block md:w-auto"
    role="group"
    aria-label="Time period"
  >
    <div
      bind:this={track}
      class="no-scrollbar relative flex w-full min-w-0 items-center gap-0.5 overflow-x-auto overscroll-x-contain md:w-auto md:overflow-visible"
    >
      <span
        class="tab-pill pointer-events-none absolute left-0 top-0 z-0 rounded-full bg-base-content"
        style={`width: ${pill.width}px; height: ${
          pill.ready ? '100%' : '0px'
        }; opacity: ${pill.ready ? 1 : 0}; transform: translateX(${pill.left}px);`}
        aria-hidden="true"
      ></span>

      {#each options as option, index (option.value)}
        {@const active = value.kind === 'preset' && value.range === option.value}
        <button
          type="button"
          bind:this={presetButtons[index]}
          class="tab-btn relative z-10 min-h-11 shrink-0 rounded-full px-3.5 text-[13px] whitespace-nowrap focus-visible:outline-offset-[-2px] md:min-h-8"
          class:text-base-100={active}
          class:font-semibold={active}
          class:text-muted={!active}
          class:hover:text-ink={!active}
          aria-pressed={active}
          onclick={() => choosePreset(option.value)}
        >
          {option.label}
        </button>
      {/each}
      <button
        type="button"
        bind:this={customButton}
        class="tab-btn relative z-10 min-h-11 shrink-0 rounded-full px-3.5 text-[13px] whitespace-nowrap focus-visible:outline-offset-[-2px] md:min-h-8"
        class:text-base-100={customActive}
        class:font-semibold={customActive}
        class:text-muted={!customActive}
        class:hover:text-ink={!customActive}
        aria-pressed={customActive}
        aria-expanded={customOpen}
        onclick={toggleCustom}
      >
        Custom
      </button>
    </div>
  </div>

  {#if customOpen}
    <div class="reveal w-full min-w-0 md:w-auto">
      <form
        class="grid w-full grid-cols-2 items-end gap-2 md:flex md:w-auto"
        onsubmit={(event) => {
          event.preventDefault()
          applyCustom()
        }}
      >
        <label class="grid min-w-0 gap-1 text-[11px] text-faint">
          From
          <input
            type="date"
            bind:value={draftFrom}
            class="min-h-11 w-full min-w-0 rounded-xl border border-rule bg-surface px-3 text-[13px] text-ink md:min-h-9 md:w-auto"
          />
        </label>
        <label class="grid min-w-0 gap-1 text-[11px] text-faint">
          To
          <input
            type="date"
            bind:value={draftTo}
            class="min-h-11 w-full min-w-0 rounded-xl border border-rule bg-surface px-3 text-[13px] text-ink md:min-h-9 md:w-auto"
          />
        </label>
        <button
          type="submit"
          class="press col-span-2 min-h-11 rounded-full bg-base-content px-4 text-[13px] font-semibold text-base-100 disabled:opacity-50 md:min-h-9"
          disabled={!customValid}
        >
          Apply
        </button>
      </form>
    </div>
  {/if}
</div>
