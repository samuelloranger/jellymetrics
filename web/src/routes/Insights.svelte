<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import {
    formatCount,
    formatPercent,
    formatWatchTime,
    percentOf,
    rangeLabel,
  } from '$lib/format'
  import type {
    GenreResponse,
    PeakHoursResponse,
    PlaybackResponse,
    PodiumResponse,
    Range,
  } from '$lib/types'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'
  import RangeSwitch from '$components/RangeSwitch.svelte'
  import PodiumList from '$components/PodiumList.svelte'
  import PeakHeatmap from '$components/PeakHeatmap.svelte'
  import CoverageNote from '$components/CoverageNote.svelte'
  import BarList from '$components/BarList.svelte'
  import DeviceList from '$components/DeviceList.svelte'
  import MethodList from '$components/MethodList.svelte'

  let range = $state<Range>('7d')
  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let podium = $state<PodiumResponse | null>(null)
  let peakHours = $state<PeakHoursResponse | null>(null)
  let genre = $state<GenreResponse | null>(null)
  let playback = $state<PlaybackResponse | null>(null)
  let failure = $state<unknown>(null)
  let genreFailure = $state<unknown>(null)
  let playbackFailure = $state<unknown>(null)
  let requestId = 0

  async function load(): Promise<void> {
    const id = ++requestId
    status = 'loading'
    genreFailure = null
    playbackFailure = null
    // The podium and peak hours carry the page; a failed genre or delivery
    // read degrades its own panel instead of blanking the whole page.
    const [podiumResult, peakResult, genreResult, playbackResult] = await Promise.allSettled([
      api.podium(range),
      api.peakHours(range),
      api.genres(range),
      api.playback(range),
    ])
    if (id !== requestId) return
    if (podiumResult.status === 'fulfilled') podium = podiumResult.value
    if (peakResult.status === 'fulfilled') peakHours = peakResult.value
    if (genreResult.status === 'fulfilled') {
      genre = genreResult.value
    } else {
      genre = null
      genreFailure = genreResult.reason
    }
    if (playbackResult.status === 'fulfilled') {
      playback = playbackResult.value
    } else {
      playback = null
      playbackFailure = playbackResult.reason
    }
    if (podiumResult.status === 'rejected') {
      failure = podiumResult.reason
      status = 'error'
    } else if (peakResult.status === 'rejected') {
      failure = peakResult.reason
      status = 'error'
    } else {
      status = 'ready'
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
  const genreErrorCopy = $derived(describeError(genreFailure))
  const playbackErrorCopy = $derived(describeError(playbackFailure))

  const genreItems = $derived(
    (genre?.genres ?? []).map((entry) => {
      const share = percentOf(entry.plays, genre?.total_plays ?? 0)
      return {
        label: entry.genre,
        value: entry.plays,
        detail: `${formatCount(entry.plays)} ${entry.plays === 1 ? 'play' : 'plays'}${
          share === null ? '' : ` · ${formatPercent(share)}`
        }`,
      }
    }),
  )

  const transcodeRows = $derived(
    (playback?.users ?? []).slice(0, 5).map((user) => ({
      ...user,
      share: percentOf(user.transcoded_seconds, user.observed_watch_seconds),
    })),
  )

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

  <div class="mt-4 grid grid-cols-1 gap-[14px] lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)] lg:items-start">
    <Panel title="Genre mix" description="Plays per genre in this range.">
      {#if genreFailure}
        <PageState
          kind="error"
          title={genreErrorCopy.title}
          body={genreErrorCopy.body}
          onretry={() => void load()}
        />
      {:else if !genre}
        <p class="text-[13px] text-muted">Loading genre mix…</p>
      {:else if genre.genres.length === 0}
        <p class="text-[13px] text-muted">No play in this range carried a genre.</p>
        <CoverageNote coverage={genre.coverage} />
      {:else}
        <BarList items={genreItems} />
        <p class="mt-3 text-[11px] leading-relaxed text-faint">
          {#if genre.total_plays > 0}
            Shares are of {formatCount(genre.total_plays)} plays.
          {/if}
          A title with several genres counts in each, so the shares add up past 100%.
        </p>
        <CoverageNote coverage={genre.coverage} />
      {/if}
    </Panel>

    <Panel title="Delivery" description="Direct play, direct stream, and transcode from observed sessions.">
      {#if playbackFailure}
        <PageState
          kind="error"
          title={playbackErrorCopy.title}
          body={playbackErrorCopy.body}
          onretry={() => void load()}
        />
      {:else if !playback}
        <p class="text-[13px] text-muted">Loading delivery…</p>
      {:else if playback.coverage.watch_time_status === 'not_tracked'}
        <p class="text-[13px] leading-relaxed text-muted">
          Watch time is not tracked yet, so there is no delivery split to show. Method and device
          numbers appear once live sessions are sampled.
        </p>
        <CoverageNote coverage={playback.coverage} />
      {:else if playback.methods.length === 0}
        <p class="text-[13px] text-muted">No observed sessions in this range yet.</p>
        <CoverageNote coverage={playback.coverage} />
      {:else}
        <MethodList methods={playback.methods} />
        <p class="mt-2 text-[11px] leading-relaxed text-faint">
          Shares are of observed watch time, not of session counts.
          {#if playback.coverage.watch_time_status === 'partial'}
            Some sessions were not sampled; shares cover the observed part only.
          {/if}
        </p>

        <h3 class="mt-5 text-[13px] font-semibold text-ink">Devices</h3>
        <div class="mt-2">
          <DeviceList devices={playback.devices} />
        </div>

        <h3 class="mt-5 text-[13px] font-semibold text-ink">Who transcodes</h3>
        {#if transcodeRows.length === 0}
          <p class="mt-2 text-[13px] text-muted">No user has observed samples in this range.</p>
        {:else}
          <ul class="mt-2 grid gap-2">
            {#each transcodeRows as user (user.user_id)}
              <li class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
                <span class="text-[13px] text-ink">{user.user_name}</span>
                <span class="shrink-0 text-[12px] text-muted tabular">
                  {#if user.share === null}
                    no observed time
                  {:else}
                    {formatPercent(user.share)} of {formatWatchTime(user.observed_watch_seconds)} observed
                  {/if}
                </span>
              </li>
            {/each}
          </ul>
        {/if}

        <CoverageNote coverage={playback.coverage} />
      {/if}
    </Panel>
  </div>
{/if}
