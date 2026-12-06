<script lang="ts">
  let {
    class: className = '',
    title = 'JellyMetrics',
  }: { class?: string; title?: string } = $props()
</script>

<!-- Swept Fin, the approved mark (brand/jellymetrics-mark.svg). -->
<svg class={className} viewBox="0 0 128 128" role="img" aria-label={title}>
  <path
    fill="currentColor"
    d="M16 18C52 24 82 40 110 64C82 88 52 104 16 110C38 86 38 42 16 18Z"
  />
</svg>
