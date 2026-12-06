// Verifies the production build after `vite build`:
// 1. the precache manifest never contains an API, image-proxy, or private path;
// 2. the manifest and every required PNG icon shipped at the right size.
// It reads only files emitted into dist/, so it also catches a misconfigured
// glob in vite.config.ts.
import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'

const dist = new URL('../dist/', import.meta.url).pathname
const failures = []

function fail(message) {
  failures.push(message)
}

if (!existsSync(dist)) {
  console.error('verify-build: dist/ is missing - run vite build first')
  process.exit(1)
}

const swPath = join(dist, 'sw.js')
if (!existsSync(swPath)) {
  fail('sw.js was not emitted')
} else {
  const sw = readFileSync(swPath, 'utf8')
  const urls = [...sw.matchAll(/"?url"?\s*:\s*"([^"]+)"/g)].map((m) => m[1])
  if (urls.length === 0) {
    fail('precache manifest is empty or unreadable')
  }
  for (const url of urls) {
    if (/(^|\/)api(\/|$)/.test(url) || url.includes('/images/')) {
      fail(`service worker precaches a private path: ${url}`)
    }
  }
  const shell = ['index.html', 'offline.html', 'manifest.webmanifest']
  for (const file of shell) {
    if (!urls.includes(file)) fail(`precache manifest is missing app-shell file: ${file}`)
  }
  const hashed = urls.filter((url) => /^assets\/.+-[A-Za-z0-9_-]{8,}\.(js|css|woff2?)$/.test(url))
  if (hashed.length === 0) fail('precache manifest has no hashed static assets')
  console.log(`verify-build: ${urls.length} precache entries, ${hashed.length} hashed assets, 0 private paths`)
}

const manifestPath = join(dist, 'manifest.webmanifest')
if (!existsSync(manifestPath)) {
  fail('manifest.webmanifest was not emitted')
} else {
  const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'))
  const required = [
    ['192x192', 'any'],
    ['512x512', 'any'],
    ['512x512', 'maskable'],
  ]
  for (const [size, purpose] of required) {
    const icon = (manifest.icons ?? []).find((i) => i.sizes === size && i.purpose === purpose)
    const file = icon ? join(dist, icon.src.replace(/^\//, '')) : null
    if (!icon || !file || !existsSync(file)) {
      fail(`manifest icon ${size} (${purpose}) is missing`)
    }
  }
}

function pngSize(file) {
  const buffer = readFileSync(file)
  if (buffer.toString('ascii', 1, 4) !== 'PNG') return null
  return { width: buffer.readUInt32BE(16), height: buffer.readUInt32BE(20) }
}

for (const [file, expected] of [
  ['icons/icon-192.png', 192],
  ['icons/icon-512.png', 512],
  ['icons/maskable-512.png', 512],
  ['icons/apple-touch-icon.png', 180],
]) {
  const path = join(dist, file)
  if (!existsSync(path)) {
    fail(`${file} is missing from dist/`)
    continue
  }
  const size = pngSize(path)
  if (!size || size.width !== expected || size.height !== expected) {
    fail(`${file} is ${size ? `${size.width}x${size.height}` : 'not a PNG'}, expected ${expected}x${expected}`)
  }
}

if (existsSync(join(dist, 'icons')) && readdirSync(join(dist, 'icons')).length === 0) {
  fail('icons/ is empty')
}

if (failures.length > 0) {
  for (const message of failures) console.error(`verify-build: ${message}`)
  process.exit(1)
}

console.log('verify-build: PWA icons and manifest OK')
