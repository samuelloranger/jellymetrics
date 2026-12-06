import { mount } from 'svelte'
import App from './App.svelte'
import './app.css'
import { initServiceWorker } from '$lib/register-sw'

const target = document.getElementById('app')
if (!target) throw new Error('JellyMetrics: missing #app mount point')

mount(App, { target })
void initServiceWorker()
