<script lang="ts">
  type Metric = { label: string; value: string; caption?: string }

  let { metrics, label = 'Summary' }: { metrics: Metric[]; label?: string } = $props()
</script>

<section class="overflow-hidden rounded-[18px] bg-rule md:rounded-[20px]" aria-label={label}>
  <div class={`grid grid-cols-2 gap-px ${metrics.length === 4 ? 'md:grid-cols-4' : 'md:grid-cols-3'}`}>
    {#each metrics as metric, index (metric.label)}
      <div
        class={`reveal bg-surface p-[17px_18px] md:p-[20px_22px] ${metrics.length % 2 === 1 && index === metrics.length - 1 ? 'col-span-2 md:col-span-1' : ''}`}
        style={`--i: ${index}`}
      >
        <p class="text-[13px] text-muted">{metric.label}</p>
        <p class="mt-2 text-[23px] font-medium leading-none tracking-tight tabular md:text-[24px]">
          {metric.value}
        </p>
        {#if metric.caption}
          <p class="mt-1.5 text-[12px] leading-snug text-faint">{metric.caption}</p>
        {/if}
      </div>
    {/each}
  </div>
</section>
