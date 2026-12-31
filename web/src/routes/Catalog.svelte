<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import { formatCount, formatDateTime, formatPercent } from '$lib/format'
  import type { CatalogResponse } from '$lib/types'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'
  import MetricStrip from '$components/MetricStrip.svelte'
  import Icon from '$components/Icon.svelte'
  import { handleRouteClick } from '$lib/router'

  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let data = $state<CatalogResponse | null>(null)
  let failure = $state<unknown>(null)

  async function load(): Promise<void> {
    status = 'loading'
    try {
      data = await api.catalog()
      status = 'ready'
    } catch (error) {
      failure = error
      status = 'error'
    }
  }

  onMount(() => {
    void load()
  })

  const errorCopy = $derived(describeError(failure))
  const typeTotal = $derived(Math.max(1, ...(data?.by_type ?? []).map((row) => row.count)))
  const resolutionTotal = $derived(
    Math.max(1, ...(data?.by_resolution ?? []).map((row) => row.count)),
  )
</script>

{#if status === 'loading'}
  <PageState kind="loading" title="Loading the catalog" body="Counting items, types, and resolution coverage." />
{:else if status === 'error'}
  <PageState kind="error" title={errorCopy.title} body={errorCopy.body} onretry={() => void load()} />
{:else if data}
  <div class="stagger space-y-[14px]">
    <MetricStrip
      label="Catalog summary"
      metrics={[
        {
          label: 'Items in the library',
          value: formatCount(data.total_items),
          caption:
            data.total_items === 0
              ? 'Nothing synced yet'
              : `Last synced ${formatDateTime(data.last_synced_at)}`,
        },
        {
          label: 'Resolution known',
          value: formatPercent(data.metadata_coverage.resolution_known_percent),
          caption: 'Unknown metadata stays unknown, never a defect',
        },
        {
          label: 'Bitrate known',
          value: formatPercent(data.metadata_coverage.bitrate_known_percent),
          caption: 'Low-bitrate review needs a known bitrate',
        },
      ]}
    />

    {#if data.total_items === 0}
      <PageState
        kind="empty"
        title="The catalog is empty"
        body="Run a sync after setup so the library counts, resolution coverage, and the quality shortlist can be computed."
      >
        <a
          href="/settings"
          data-route
          onclick={handleRouteClick}
          class="press inline-flex min-h-11 w-fit items-center gap-1 rounded-full bg-base-content px-5 text-[13px] font-semibold text-base-100"
        >
          Go to sync
          <Icon name="chevron" class="size-4" />
        </a>
      </PageState>
    {:else}
      <div class="stagger grid grid-cols-1 gap-[14px] lg:grid-cols-2">
        <Panel title="By type" description="Counts from the Jellyfin catalog.">
          {#if data.by_type.length === 0}
            <p class="text-[13px] text-muted">Type breakdown is not available yet.</p>
          {:else}
            <ul class="space-y-3">
              {#each data.by_type as row, index (row.type)}
                <li>
                  <div class="flex items-baseline justify-between gap-3 text-[13px]">
                    <span class="text-ink">{row.type}</span>
                    <span class="tabular text-muted">{formatCount(row.count)}</span>
                  </div>
                  <div class="mt-1.5 h-1.5 overflow-hidden rounded-full bg-raised" aria-hidden="true">
                    <div
                      class="bar-fill h-full rounded-full bg-accent"
                      style={`width: ${Math.max(4, Math.round((row.count / typeTotal) * 100))}%; --i: ${index}`}
                    ></div>
                  </div>
                </li>
              {/each}
            </ul>
          {/if}
        </Panel>

        <Panel title="By resolution" description="Unknown resolution stays in its own bucket.">
          {#if data.by_resolution.length === 0}
            <p class="text-[13px] text-muted">Resolution breakdown is not available yet.</p>
          {:else}
            <ul class="space-y-3">
              {#each data.by_resolution as row, index (row.resolution)}
                <li>
                  <div class="flex items-baseline justify-between gap-3 text-[13px]">
                    <span class="text-ink">{row.resolution}</span>
                    <span class="tabular text-muted">{formatCount(row.count)}</span>
                  </div>
                  <div class="mt-1.5 h-1.5 overflow-hidden rounded-full bg-raised" aria-hidden="true">
                    <div
                      class="bar-fill h-full rounded-full bg-accent"
                      style={`width: ${Math.max(4, Math.round((row.count / resolutionTotal) * 100))}%; --i: ${index}`}
                    ></div>
                  </div>
                </li>
              {/each}
            </ul>
          {/if}
        </Panel>
      </div>
    {/if}
  </div>
{/if}
