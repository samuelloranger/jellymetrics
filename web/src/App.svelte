<script lang="ts">
  import { onMount } from 'svelte'
  import { get } from 'svelte/store'
  import AppShell from '$components/AppShell.svelte'
  import { initRouter, replaceRoute, route, routeParam } from '$lib/router'
  import { refreshSetupStatus, setupStatus } from '$lib/setup-store'
  import Overview from './routes/Overview.svelte'
  import Activity from './routes/Activity.svelte'
  import Insights from './routes/Insights.svelte'
  import Catalog from './routes/Catalog.svelte'
  import Quality from './routes/Quality.svelte'
  import Settings from './routes/Settings.svelte'
  import User from './routes/User.svelte'
  import Setup from './routes/Setup.svelte'

  onMount(() => {
    const teardown = initRouter()
    void gate()
    return teardown
  })

  /**
   * Setup is the only redirect the shell owns: a fresh server sends the browser
   * to /setup, and an already-configured server never shows the setup flow.
   */
  async function gate(): Promise<void> {
    const result = await refreshSetupStatus()
    if (result.kind === 'required') {
      if (get(route).id !== 'setup') replaceRoute('/setup')
    } else if (result.kind === 'complete') {
      if (get(route).id === 'setup') replaceRoute('/overview')
    }
  }
</script>

{#if $route.id === 'setup'}
  <div class="page-enter">
    <Setup />
  </div>
{:else}
  <AppShell setup={$setupStatus}>
    {#key `${$route.id}:${$routeParam ?? ''}`}
      <div class="page-enter">
        {#if $route.id === 'overview'}
          <Overview />
        {:else if $route.id === 'activity'}
          <Activity />
        {:else if $route.id === 'insights'}
          <Insights />
        {:else if $route.id === 'catalog'}
          <Catalog />
        {:else if $route.id === 'quality'}
          <Quality />
        {:else if $route.id === 'settings'}
          <Settings />
        {:else if $route.id === 'user'}
          <User userId={$routeParam ?? ''} />
        {/if}
      </div>
    {/key}
  </AppShell>
{/if}
