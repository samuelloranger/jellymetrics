/// <reference types="vitest/config" />
import { fileURLToPath, URL } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import tailwindcss from '@tailwindcss/vite'
import { defineConfig } from 'vitest/config'
import { VitePWA } from 'vite-plugin-pwa'

// App-shell files are the only non-hashed files in the precache manifest.
// Everything else is a Vite-emitted, content-hashed asset. /api/* is never
// precached or runtime-cached (see src/lib/sw-policy.ts and src/sw.ts).
export const SHELL_FILES = [
  'index.html',
  'offline.html',
  'manifest.webmanifest',
  'favicon.svg',
  'icons/icon-192.png',
  'icons/icon-512.png',
  'icons/maskable-512.png',
  'icons/apple-touch-icon.png',
]

export default defineConfig({
  plugins: [
    svelte(),
    tailwindcss(),
    VitePWA({
      strategies: 'injectManifest',
      srcDir: 'src',
      filename: 'sw.ts',
      registerType: 'prompt',
      injectRegister: false,
      manifest: {
        name: 'JellyMetrics',
        short_name: 'JellyMetrics',
        description: 'A calm, private analytics view for one Jellyfin server.',
        id: '/overview',
        start_url: '/overview',
        scope: '/',
        display: 'standalone',
        orientation: 'portrait-primary',
        background_color: '#0e0d0c',
        theme_color: '#0e0d0c',
        categories: ['entertainment', 'utilities'],
        icons: [
          { src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
          { src: '/icons/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
          { src: '/icons/maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
        ],
      },
      injectManifest: {
        globPatterns: ['**/*.{js,css,woff,woff2}', ...SHELL_FILES],
        globIgnores: ['**/*.map'],
      },
    }),
  ],
  resolve: {
    alias: {
      $lib: fileURLToPath(new URL('./src/lib', import.meta.url)),
      $components: fileURLToPath(new URL('./src/components', import.meta.url)),
    },
    ...(process.env.VITEST ? { conditions: ['browser'] } : {}),
  },
  build: {
    target: 'es2022',
    cssCodeSplit: true,
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.ts'],
    restoreMocks: true,
  },
})
