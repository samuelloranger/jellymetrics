# Design system

## Direction

True-black flat media UI. Warm near-black ground, lightness-only elevation,
one projector-amber data hue, Inter, cover art, and a compact watch-podium
identity. No gradients, glass, glow, widget tiles, or opening modals.

## Tokens

```css
:root {
  --ground: #0e0d0c;
  --surface: #181716;
  --raised: #2a2a2a;
  --rule: #242220;
  --text: #ffffff;
  --muted: #b4b4b4;
  --faint: #949494;
  --accent: #f2b33d;
  --positive: #c6f24e;
  --negative: #e5484d;
  --warning: #e5a93b;
  --radius-card: 20px;
  --radius-control: 999px;
  --gap: 14px;
  --pad: 22px;
}
```

Map these to daisyUI semantic tokens. Do not hard-code hex values in components.

## Type

- Self-host Inter variable with `@fontsource-variable/inter`.
- Title 20-24px/600, section 16px/600, KPI 24px/500, body 14px/400.
- Metadata and axis ticks may be 11-12px; primary labels/data are 13-14px.
- Tabular numerals on every metric, table, and updating value.
- Sentence case. No tracked uppercase labels.

## Shell

- Desktop: 220px sidebar, fluid canvas, 29-34px gutters.
- Mobile: fixed four-item bottom navigation with safe-area padding.
- Active nav changes text brightness, not accent color.
- Settings is a gear link in the page header.
- One primary action per screen: inverted white pill.

## Components and states

- Panels use `--surface`, 20px radius, no border or shadow at rest.
- Separate nested panels with `--raised` or a tone step.
- Every block has loading, empty, zero, partial, stale, and error states.
- Missing values render as `—`; zeros render as `0`.
- Touch targets are at least 44x44px on mobile.
- Visible focus, reduced-motion support, and no color-only meaning.
- Charts include accessible text summaries and use one hue.

## Product-specific elements

- Watch podium: rank number, stable user initial, observed-watch-time bar, play count as secondary text; ranks by play count only when watch time is untracked. Each row is a link to that user's page.
- Ranking lists (genres, devices, top shows): label, single amber bar on `--raised`, value right-aligned in tabular digits. No pie charts, no multi-hue legends.
- Delivery split: direct play vs transcode shown as one stacked amber/neutral bar plus a sentence with the seconds share, so the number is readable without color.
- Peak hours: weekday-by-hour heatmap with a text peak summary.
- Recent activity: the show poster for episodes (Jellyfin's episode image is a
  still frame), the item poster for movies, title, user, local time, duration
  only when observed.
- Watching now: same row shape as recent activity, plus a thin amber progress
  bar on `--rule` and the time left in the right column; a paused row reads
  "Paused" instead of counting down.
- Quality: reason, confidence, and evidence facts; never an automatic verdict.
  Ignore sits as a small outlined pill at the end of the row's fact line ("Ignore
  show" for episodes, "Ignore" for movies), and ignored titles live in a second
  panel with a Restore button, so the shortlist itself stays about files.

## Brand assets

Approved mark: **Swept Fin**. Source SVGs live in `brand/`:

- `brand/jellymetrics-mark.svg` — amber mark for dark surfaces.
- `brand/jellymetrics-icon.svg` — PWA/app icon source.

The mark is a new curved play-fin shape, not Jellyfin's nested-triangle logo.

## Reference preview

`https://glim.samlo.cloud/jellymetrics-preview/`

The preview uses sample data. Production must render real API data and honest
coverage labels.
