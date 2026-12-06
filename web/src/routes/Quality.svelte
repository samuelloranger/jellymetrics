<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import { formatCount } from '$lib/format'
  import type { QualityFinding } from '$lib/types'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'

  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let items = $state<QualityFinding[]>([])
  let cursor = $state<string | null>(null)
  let failure = $state<unknown>(null)
  let loadingMore = $state(false)

  async function load(): Promise<void> {
    status = 'loading'
    try {
      const page = await api.quality()
      items = page.items
      cursor = page.next_cursor
      status = 'ready'
    } catch (error) {
      failure = error
      status = 'error'
    }
  }

  async function loadMore(): Promise<void> {
    if (!cursor || loadingMore) return
    loadingMore = true
    try {
      const page = await api.quality(cursor)
      items = [...items, ...page.items]
      cursor = page.next_cursor
    } catch (error) {
      failure = error
    } finally {
      loadingMore = false
    }
  }

  onMount(() => {
    void load()
  })

  const errorCopy = $derived(describeError(failure))

  function facts(finding: QualityFinding): string[] {
    const rows: string[] = []
    if (finding.facts.width && finding.facts.height) {
      rows.push(`${formatCount(finding.facts.width)} × ${formatCount(finding.facts.height)}`)
    }
    if (finding.facts.bitrate) {
      rows.push(`${(finding.facts.bitrate / 1_000_000).toFixed(1)} Mbps`)
    }
    if (finding.facts.codec) rows.push(finding.facts.codec)
    if (finding.facts.container) rows.push(finding.facts.container)
    return rows
  }

  const confidenceLabel: Record<QualityFinding['confidence'], string> = {
    low: 'Low confidence',
    medium: 'Medium confidence',
    high: 'High confidence',
  }
</script>

{#if status === 'loading'}
  <PageState kind="loading" title="Loading the review shortlist" body="Reading the latest quality findings." />
{:else if status === 'error'}
  <PageState kind="error" title={errorCopy.title} body={errorCopy.body} onretry={() => void load()} />
{:else}
  <div class="space-y-[14px]">
    <p class="rounded-2xl bg-surface px-4 py-3 text-[12px] leading-relaxed text-muted">
      Findings are explainable review candidates, not verdicts. Missing metadata is reported as unknown.
      Width decides resolution problems: letterboxed 1920×960 is not defective.
    </p>

    {#if items.length === 0}
      <PageState
        kind="empty"
        title="No quality findings"
        body="Nothing currently matches the review rules. That is an honest shortlist, not a statement that every file is perfect."
      />
    {:else}
      <Panel
        title={cursor
          ? `Showing ${formatCount(items.length)} findings`
          : `${formatCount(items.length)} ${items.length === 1 ? 'finding' : 'findings'}`}
        description="Read-only. Nothing here writes to Sonarr, Radarr, or your files."
      >
        <ul class="divide-y divide-rule">
          {#each items as finding (finding.id)}
            <li class="flex items-start gap-3 py-4 first:pt-0 last:pb-0">
              <span
                class="relative grid size-12 shrink-0 place-items-center overflow-hidden rounded-xl bg-raised text-[12px] text-muted"
                aria-hidden="true"
              >
                {finding.item_name.slice(0, 1).toUpperCase()}
                {#if finding.poster_url}
                  <img
                    src={finding.poster_url}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    class="absolute inset-0 size-full object-cover"
                    onerror={(event) => {
                      const image = event.currentTarget as HTMLImageElement
                      image.style.display = 'none'
                    }}
                  />
                {/if}
              </span>

              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-baseline justify-between gap-x-3">
                  <p class="truncate text-[14px] font-medium text-ink">{finding.item_name}</p>
                  <span class="text-[11px] text-muted">{confidenceLabel[finding.confidence]}</span>
                </div>
                {#if finding.series_name}
                  <p class="truncate text-[12px] text-faint">{finding.series_name}</p>
                {/if}
                <p class="mt-1 text-[13px] text-muted">{finding.reason}</p>
                {#if facts(finding).length > 0}
                  <p class="mt-1 flex flex-wrap gap-x-2 text-[11px] text-faint">
                    {#each facts(finding) as fact, index (index)}
                      <span>{fact}{index < facts(finding).length - 1 ? ' ·' : ''}</span>
                    {/each}
                  </p>
                {:else}
                  <p class="mt-1 text-[11px] text-faint">No technical facts available for this item.</p>
                {/if}
                <p class="mt-1 text-[11px] text-faint">
                  {finding.item_type} · score <span class="tabular">{finding.score}</span>
                </p>
              </div>
            </li>
          {/each}
        </ul>

        {#if cursor}
          <div class="mt-4">
            <button
              type="button"
              class="min-h-11 rounded-full border border-rule px-5 text-[13px] font-semibold text-ink hover:bg-raised disabled:opacity-50"
              disabled={loadingMore}
              onclick={() => void loadMore()}
            >
              {loadingMore ? 'Loading…' : 'Load more findings'}
            </button>
          </div>
        {/if}
      </Panel>
    {/if}
  </div>
{/if}
