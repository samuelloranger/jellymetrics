<script lang="ts">
  export type IconName =
    | 'overview'
    | 'activity'
    | 'insights'
    | 'catalog'
    | 'quality'
    | 'settings'
    | 'user'
    | 'refresh'
    | 'close'
    | 'lock'
    | 'offline'
    | 'chevron'

  let { name, class: className = 'size-5' }: { name: IconName; class?: string } = $props()
</script>

<svg
  class={className}
  viewBox="0 0 24 24"
  fill="none"
  stroke="currentColor"
  stroke-width="1.75"
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
  focusable="false"
>
  {#if name === 'overview'}
    <rect x="3" y="3" width="7" height="7" rx="1.5" />
    <rect x="14" y="3" width="7" height="7" rx="1.5" />
    <rect x="3" y="14" width="7" height="7" rx="1.5" />
    <rect x="14" y="14" width="7" height="7" rx="1.5" />
  {:else if name === 'activity'}
    <path d="M3 12h4l2.5-7 4.5 14 2.5-7h4.5" />
  {:else if name === 'insights'}
    <path d="M4 20V10" />
    <path d="M10 20V4" />
    <path d="M16 20v-6" />
    <path d="M22 20H2" />
  {:else if name === 'catalog'}
    <rect x="3" y="4" width="18" height="16" rx="2.5" />
    <path d="M7 4v16" />
    <path d="M11 9h6" />
    <path d="M11 13h6" />
  {:else if name === 'quality'}
    <path d="M12 3l7 3v5.5c0 4.4-3 7.9-7 9.5-4-1.6-7-5.1-7-9.5V6l7-3z" />
    <path d="M8.8 12.2l2.1 2.1 4.3-4.4" />
  {:else if name === 'settings'}
    <circle cx="12" cy="12" r="3" />
    <path
      d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.09a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51h.09a1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.09a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"
    />
  {:else if name === 'user'}
    <circle cx="12" cy="8" r="3.5" />
    <path d="M5 20c0-3.9 3.1-7 7-7s7 3.1 7 7" />
  {:else if name === 'refresh'}
    <path d="M20 11a8 8 0 1 0-2.3 5.7" />
    <path d="M20 4v7h-7" />
  {:else if name === 'close'}
    <path d="M6 6l12 12M18 6L6 18" />
  {:else if name === 'lock'}
    <rect x="4" y="10" width="16" height="11" rx="2.5" />
    <path d="M8 10V7a4 4 0 0 1 8 0v3" />
  {:else if name === 'offline'}
    <path d="M3 3l18 18" />
    <path d="M8.6 5.4A9 9 0 0 1 21 12" />
    <path d="M3 12a9 9 0 0 1 2.4-2.8" />
    <path d="M6.8 15.2a6.4 6.4 0 0 1 9.4-.8" />
    <path d="M10 18.6a3 3 0 0 1 4 .2" />
  {:else if name === 'chevron'}
    <path d="M9 6l6 6-6 6" />
  {/if}
</svg>
