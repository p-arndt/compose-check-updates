# The TUI

[← README](../README.md) · [CLI](cli.md) · [Configuration](configuration.md) · [Guides](guides.md) · [TUI](tui.md) · [JSON output](json.md) · [Troubleshooting](troubleshooting.md)

![The ccu TUI with the detail column open](../assets/tui-details.png)

Updates grouped per Compose file, streaming in as registries answer. The cursor
starts on the first image, and the footer always names what the keys do on the
line it is on — the whole tool is the arrows, `space`, `enter` and `a`:

```
space tick  ←→ version  enter details  a apply  ? help
```

You decide per row which version gets written, so a major bump never sneaks in.
`a` writes nothing by itself: it opens a review of every ticked change, and
`enter` there is what writes. Afterwards `ccu` offers to `docker compose up -d`
the affected files.

## All keys

| Key | Action |
| --- | ------ |
| `↑` `↓` (or `k` `j`) | Move |
| `space` | Tick the row. On a file header: tick / untick everything in that file |
| `←` `→` (or `h` `l`) | On a row: the smaller / newer version. On a file header: fold / unfold |
| `enter` | On a row: open its details. On a file header: fold / unfold |
| `tab` / `shift+tab` | Next / previous filter tab |
| `1`–`5` | Jump to a tab: All, Major, Minor, Patch, Digest |
| `s` | Cycle the strategy for **all** rows: safe, minor, latest |
| `a` | Review & apply the ticked rows (`enter` writes, `esc` goes back, `space` unticks) |
| `p` | List or hide the floating tags |
| `r` | Read the release notes between the current and the target tag (`esc`/`q`/`r` closes) |
| `i` | Show the issues logged during the scan (offered only when there are any) |
| `?` | Help |
| `esc` | Back out of whatever has the keyboard (never quits) |
| `q` | Quit |

`pgup` `pgdn` `home` `end` jump through the list. After writing, `y` / `n`
answers the restart question.

In the details column (after `enter`): `↑` `↓` move between the fields, `←` `→`
change the focused one, `esc` returns to the list.

On a terminal too narrow for two columns the detail column moves *below* the
list rather than disappearing — the cap has no key of its own.

Where the image says where it is built from and that repository lives on GitHub
or GitLab, `r` shows the release notes of every release between the tag you run
and the one you are about to write, rendered in the terminal. The detail column
counts them (`2 releases · r to read`) and links the release page, cut back to
the releases list when the column is too narrow. Unauthenticated GitHub allows
60 requests an hour; set `GITHUB_TOKEN` or `GH_TOKEN` (`GITLAB_TOKEN` for
GitLab) to lift that. Notes are cached with the registry answers for at least
an hour, and `--refresh` fetches them again.

## Tabs vs. strategy — which version actually gets written

The tabs (`tab`, or `1`–`5`) decide which rows are _visible_; the strategy (`s`) decides
which version gets _written_, and `←` `→` on a row override it for that image.
The strategy starts at `latest`, so out of the box you are offered the highest
available version. At `minor`, an image on `traefik:v2.9.3` with `3.7.8`
available re-points to the latest `2.11.x`; at `safe`, to `2.9.4`.

Only levels an image actually has are offered — `‹+2›` after a version means two
other levels exist. A row with nothing at the current strategy shows as
`no patch update` and cannot be ticked.

An image whose tags ccu could read nothing from shows as `! … unreadable · …`
and is never applied. On that row the sidebar grows a **versioning** field:
stepping it to `loose` saves the scheme to your config and re-checks that image
straight away — a repository ccu could not read is fixed where the problem is
shown.

The TUI always resolves **all** levels, regardless of `-patch`, `-minor`,
`-major` or `-f`. Those flags govern `ccu check` only.
