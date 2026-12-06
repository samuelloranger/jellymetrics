<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import { rangeLabel } from '$lib/format'
  import type { PeakHoursResponse, PodiumResponse, Range } from '$lib/types'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'
  import RangeSwitch from '$components/RangeSwitch.svelte'
  import PodiumList from '$components/PodiumList.svelte'
  import PeakHeatmap from '$components/PeakHeatmap.svelte'
  import CoverageNote from '$components/CoverageNote.svelte'

  let range = $state<Range>('7d')
  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let podium = $state<PodiumResponse | null>(null)
  let peakHours = $state<PeakHoursResponse | null>(null)
  let failure = $state<unknown>(null)
  let requestId = 0

  async function load(): Promise<void> {
    const id = ++requestId
    status = 'loading'
    try {
      const [nextPodium, nextPeak] = await Promise.all([api.podium(range), api.peakHours(range)])
      if (id !== requestId) return
      podium = nextPodium
      peakHours = nextPeak
      status = 'ready'
    } catch (error) {
      if (id !== requestId) return
      failure = error
      status = 'error'
    }
  }

  onMount(() => {
    void load()
  })

  function changeRange(next: Range): void {
    if (next === range) return
    range = next
    void load()
  }

  const errorCopy = $derived(describeError(failure))

  // The podium ranks by observed watch time; say so, and say when coverage is
  // partial or missing instead of implying the ladder is complete.
  function podiumNote(status: string | undefined): string {
    if (status === 'not_tracked') return 'Watch time not tracked yet · ranked by plays'
    if (status === 'partial') return 'Ranked by observed watch time · partial coverage'
    return 'Ranked by observed watch time'
  }
</script>

<div class="flex flex-wrap items-center justify-between gap-3">
  <p class="text-[12px] text-faint">{rangeLabel(range)}</p>
  <RangeSwitch value={range} onchange={changeRange} />
</div>

{#if status === 'loading' && !podium}
  <div class="mt-4">
    <PageState kind="loading" title="Loading insights" body="Ranking plays and grouping playback starts by local hour." />
  </div>
{:else if status === 'error'}
  <div class="mt-4">
    <PageState kind="error" title={errorCopy.title} body={errorCopy.body} onretry={() => void load()} />
  </div>
{:else if podium && peakHours}
  <div class="mt-4 grid grid-cols-1 gap-[14px] lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)] lg:items-start">
    <Panel title="Watch podium" description={podiumNote(podium.coverage.watch_time_status)}>
      <PodiumList entries={podium.entries} coverage={podium.coverage} />
      <CoverageNote coverage={podium.coverage} />
    </Panel>

    <Panel
      title="Peak hours"
      description={`Playback starts grouped by weekday and hour in ${peakHours.timezone}.`}
    >
      <PeakHeatmap cells={peakHours.cells} peak={peakHours.peak} timezone={peakHours.timezone} />
      <CoverageNote coverage={peakHours.coverage} />
    </Panel>
  </div>
{/if}
