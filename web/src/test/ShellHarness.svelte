<script lang="ts">
  import AppShell from '$components/AppShell.svelte'
  import type { SetupStatus } from '$lib/types'

  let { setup = null }: { setup?: SetupStatus | null } = $props()
</script>

<AppShell {setup}>
  <p>Harness content</p>
</AppShell>
