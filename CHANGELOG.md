# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## 0.15.0 - 2026-12-14

### Changed

- Breaking: a no longer selects everything. It opens a review of every change as a diff before anything is written (enter writes, esc goes back). space ticks a row, or a whole file on its header
- Breaking: left/right on a row switch it between its patch, minor and major release, enter opens the details panel, and s replaces t for the strategy
- The interactive view is redesigned: a header with filter tabs (tab or 1-5) and the strategy (s), one section per compose file instead of a folder tree, a coloured level badge on every row, and a details panel listing every version the image can move to

### Removed

- Breaking: the top bar and the keys A, f, n, t, u, m, z, C, E, +, -, ctrl+a and ctrl+n are gone. tab now switches the filter tab, and ? shows every key on one short panel

## 0.14.2 - 2026-11-20

### Security

- Bump golang.org/x/net to v0.63.0, fixing a denial of service in its HTML parser that the release-notes view could hit (GHSA-5cv4-jp36-h3mw)

## 0.14.1 - 2026-10-05

### Fixed

- Answering n to the restart question after A returns to the list instead of quitting, so you can apply more updates; q still quits.

## 0.14.0 - 2026-09-25

### Added

- The interactive view reads the release notes between your tag and the target: press r on an image to see every GitHub or GitLab release in that range, rendered in the terminal. The detail column counts them and links the real release page. Set GITHUB_TOKEN or GH_TOKEN to lift GitHub's anonymous rate limit.

### Fixed

- The release link no longer points at a tag the forge does not have when the image tag is shorter than the release tag (0.28 against 0.28.0), and a too-narrow detail column falls back to the releases list rather than the bare repository.

## 0.13.1 - 2026-09-24

### Fixed

- An image on its first stable release (e.g. `rustfs/rustfs:1.0.0`) whose repository otherwise holds only prereleases or suffixed variants is reported as up to date instead of unreadable (`no-comparable-tag`).

## 0.13.0 - 2026-09-05

### Added

- A digest-pinned tag that was re-pushed is reported as an update, even though its version never changed
- Every update now carries the link to its release notes: `release_url` and `source_url` in the JSON output, read from the image's `org.opencontainers.image.source` label, and shown in the TUI detail column
- Every update shows when its tag was published (`published` in the JSON output, `3d ago` in the report and the TUI), and `min_age` — run-wide, per image or `-min-age 7d` — holds back tags younger than that in favour of the newest one old enough
- `-image` restricts a run to matching images: `ccu check -image traefik` finds `library/traefik`, `-image 'ghcr.io/immich-app/*'` globs the full name, and filtered-out images cost no registry request
- Image tags kept in a variable now work: `app:${APP_VERSION}` is resolved from the `.env` beside the compose file, and an update is written back to that `.env` line
- Registry answers are cached briefly on disk, so reopening the TUI or running a check right after one no longer costs a round of rate-limited lookups; -refresh bypasses it

### Changed

- A tag built from a variable nothing defines now names the missing variable and the `.env` it belongs in

### Fixed

- An image that is the only release in its repository is no longer reported as unreadable
- Capping an image in the sidebar no longer makes its recorded versioning read as default until the next start
- ccu version prints to stdout, so the version can be captured in a script
- Log lines with several extra details keep the order they were logged in instead of shuffling between runs
- The bar's apply count and the N selected status line no longer count rows the apply will skip, such as one that became unreadable on a re-check or lost its target.
- The warning about serving cached registry data now shows how old that data is
