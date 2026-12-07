<script lang="ts">
  import { formatCount, formatWatchTime } from '$lib/format'
  import type { DeviceEntry } from '$lib/types'

  let {
    devices,
    showWatchTime = true,
    empty = 'No devices with observed sessions in this range.',
  }: { devices: DeviceEntry[]; showWatchTime?: boolean; empty?: string } = $props()
</script>

{#if devices.length === 0}
  <p class="text-[13px] text-muted">{empty}</p>
{:else}
  <ul class="grid">
    {#each devices as device, index (index)}
      <li
        class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 border-t border-rule py-2.5 first:border-t-0 first:pt-0 last:pb-0"
      >
        <span class="min-w-0">
          <span class="block text-[13px] text-ink">{device.device_name || 'Unknown device'}</span>
          {#if device.client_name}
            <span class="block text-[11px] text-faint">{device.client_name}</span>
          {/if}
        </span>
        <span class="shrink-0 text-[12px] text-muted tabular">
          {formatCount(device.sessions)}
          {device.sessions === 1 ? 'session' : 'sessions'}
          {#if showWatchTime}
            · {formatWatchTime(device.observed_watch_seconds)}
          {/if}
        </span>
      </li>
    {/each}
  </ul>
{/if}
