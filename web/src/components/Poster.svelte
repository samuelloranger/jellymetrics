<script lang="ts">
  let {
    src = null,
    name,
    class: className = 'h-14 w-[42px] rounded-[7px]',
  }: { src?: string | null; name: string; class?: string } = $props()

  let loaded = $state(false)
  let failed = $state(false)

  // A new image source starts hidden again so it fades in rather than popping.
  $effect(() => {
    src
    loaded = false
    failed = false
  })
</script>

<span
  class={`relative grid shrink-0 place-items-center overflow-hidden bg-raised text-[13px] font-semibold text-muted ${className}`}
  aria-hidden="true"
>
  {name.slice(0, 1).toUpperCase()}
  {#if src && !failed}
    <img
      {src}
      alt=""
      loading="lazy"
      decoding="async"
      class="absolute inset-0 size-full object-cover transition-opacity duration-300"
      class:opacity-0={!loaded}
      onload={() => (loaded = true)}
      onerror={() => (failed = true)}
    />
  {/if}
</span>
