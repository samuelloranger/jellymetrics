# Quality rules

Quality is a read-only review shortlist. Findings are explainable, versioned,
and never automatic deletion or upgrade actions.

## Shared rules

- Use video width, not height. A 1920x960 file is letterboxed, not defective.
- Missing width, bitrate, codec, or container is unknown metadata, not proof of
  bad quality.
- Do not flag duplicate audio tracks in v1.
- Do not inspect local files or write to Sonarr/Radarr in v1.
- Recompute findings after catalog sync and persist the rule version.

## Rule `sd-width` v1

- Condition: known video width greater than zero and less than or equal to 720.
- Confidence: `high`.
- Score: `90`.
- Reason: `Video width is 720px or lower; review for a higher-resolution source.`
- Facts: width, height, bitrate, codec, container when known.

This intentionally catches DVD-tier 720x576 material without treating 1280x720
as defective.

## Rule `low-bitrate` v1

- Condition: known video bitrate greater than zero, known width at least 1280,
  and video bitrate below 1,000,000 bits/second.
- Confidence: `low`.
- Score: `60`.
- Reason: `Video bitrate is below 1 Mbps at 1280px or wider; verify the source.`
- Facts: width, height, bitrate, codec, container when known.

Low bitrate is a review signal only. It may be legitimate for animation, dark
content, or efficient encodes.

## Ordering and identity

- Finding ID is stable: `<item_id>:<rule_id>:<rule_version>`.
- Sort by score descending, then item name ascending, then item ID.
- Replace prior findings for an item when its media facts change.
- Catalog metadata coverage reports unknown resolution and bitrate separately;
  unknown values never become quality findings.
