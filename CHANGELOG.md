# Changelog

## Unreleased

### Fixed

- **Uptime in LXC containers** - The banner showed the uptime of the machine that runs the container, for example 40 days in a container that had just started. It now reads `/proc/uptime`, as `uptime` does, and shows the container's own.
- **"Last login" is no longer a tmux pane or a mosh session** - tmux, screen, mosh and some desktop terminals add their windows to the login history on many systems (tmux on Debian 12, Ubuntu 24.04, Fedora and Arch). The banner then said `14h ago from tmux(812).%3`, or `just now from mosh [812]` in every mosh session. It now skips those records and shows the login before this one.
- **A slow helper program no longer costs the System section** - sysgreet started `sw_vers` on a Mac, and `lsb_release` on Debian and its relatives, to learn the OS version. When that took too long, the OS line, uptime, user and time were all missing. On a Mac it now asks the kernel, and on Linux it reads `/etc/os-release`. Kali now shows its version instead of `kali-rolling`.
- **Small display fixes** - On Windows, a connection named `Local Area Connection` was taken for the loopback interface, because its name starts with `lo`, and was not listed. An empty `NO_COLOR` no longer turns colors off, as [no-color.org](https://no-color.org) asks. `sysgreet --text Tea Pot` drew only `TEA` without a word; it now says that text with spaces needs quotes.

## v1.3.2

### Fixed

- **Small config and display fixes** - Section names in `layout.sections` can be written with capitals; `System` used to drop that section in silence. `SYSGREET_DEBUG=1` lists names that sysgreet does not know. A home folder with a `$` in its name works. Debian testing no longer shows its version twice.
- **Uptime and OS version no longer depend on unrelated facts** - sysgreet asked the system for nine facts at once and got nothing if one of them failed. On a Mac this happened when a job ran it with a short `PATH`, such as cron's. It now asks only for what the banner shows. On a Mac the banner is also faster: 14 ms instead of 37 ms in one test.
- **`--init-config` keeps a link to a missing config** - With a config linked from a dotfiles folder that was not there yet, `--init-config` replaced the link with a starter file, even with `--config-policy keep`. The link now counts as an existing config: `keep` leaves it alone, and `overwrite` moves it to a backup first.
- **Config problems are reported** - A `--config` or `SYSGREET_CONFIG` path that does not exist was ignored in silence. It now prints the warning that v1.3.0 announced. The warning stays on one line when a config has several mistakes, and it gives the line for TOML too. `SYSGREET_DEBUG=1` lists misspelled and unknown keys. A TOML file that starts with a byte order mark, as some Windows editors write, is now read.
- **Terminals that report no size** - Serial consoles and terminals opened by a script can report 0 columns. The banner was then drawn at full width and wrapped. It now assumes 80 columns there, unless `COLUMNS` is set.
- **"Last login" after `sudo -i` and in new panes** - In a root shell opened with `sudo -i` it could show the login before the last one. In a new tmux pane or tab it could show a much older login, or nothing, when its terminal name had been used before. It now checks whether the login on the terminal is still open, and who logged in.
- **`--text` keeps every character** - The default font and ANSI Shadow have no glyph for `" ' + = \ { | } ~` and the backtick, and Blocks has none for `$`. Those characters vanished: `DON'T` came out as `DONT` and `C++` as `C`. Text with such a character is now drawn in the `standard` font.
- **A single color works** - `ascii.color` and `SYSGREET_ASCII_COLOR` had no effect, because the built-in gradient always won. A color now replaces it. In a config file with both, the gradient still wins. The environment variable also replaces a gradient from the file.
- **Hostname survives a slow system probe** - On a loaded host the system probe can miss the 250 ms deadline. The banner then said "SYSGREET" and `--json` reported `"hostname": "sysgreet"`. The hostname is now read separately, so it no longer depends on the probe.
- **`--init-config` finds a config at any default path** - It only looked at `~/.config/sysgreet/config.yaml`. With a config at `config.yml`, `config.toml` or `~/.sysgreet.*`, it wrote a new `config.yaml` that took precedence, so the existing one stopped working, even with `--config-policy keep`. The policy now applies to the config in use.
- **A failed overwrite keeps your config** - `--init-config --config-policy overwrite` moved the old config to its backup name before writing the new one. If the write failed, for example on a full disk, no config was left in place. The new file is now written first, and the old one moves back if it cannot be replaced.

## v1.3.1

### Changed

- **Dependencies** - `golang.org/x/sys` 0.49.0 and `golang.org/x/term` 0.47.0. No behavior changes.

## v1.3.0

### Upgrade notes

- Building from source needs Go 1.26 or later.
- `--config-policy` and `SYSGREET_CONFIG_POLICY` now only affect `--init-config`; a normal run never writes a config. Hosts that relied on the first login creating `~/.config/sysgreet/config.yaml` should run `sysgreet --init-config` once (built-in defaults apply until then).
- Scripts parsing `--json` `lines` text should switch to the new `items` or `data` fields; the line format changed with the layout.
- Shell snippets copied from the old README should gain the interactive guard shown in "Wire into your shell".

### Changed

- **Dashboard layout** - Sections render as aligned label/value columns and sit side by side when the terminal is wide enough: at 140 columns the info panel is 5 lines instead of 17, and at 80 columns System and Network share a row. Piped output still stacks. Memory, disk, and load render as usage meters colored by threshold; titles take the art's first gradient color and labels are dimmed.
- **Narrow terminals degrade gracefully** - Details drop and meters shrink before any value is clipped, and no line exceeds the width at any size.
- **`--json` items** - Each section now also carries structured `items` (label, value, detail, meter, level). `lines` and `data` are unchanged in shape, and the System section's `data` now has exact values (`uptime_seconds`, RFC 3339 `time` and `last_login`, `last_login_from`); the `lines` text follows the new format (`Mem: 23% 3.7/16.0 GiB`).
- **A login banner never breaks a login** - Normal runs no longer write a config file or prompt. On a fresh host, `ssh host cmd`, cron, and Ansible runs previously exited with `config policy required` on every invocation until someone logged in with a terminal; they now render from built-in defaults. Writing the starter config is an explicit `sysgreet --init-config` (it refuses extensions the loader cannot read, and refuses to guess a location when there is no home directory), and `--config-policy`/`SYSGREET_CONFIG_POLICY` now only apply to it.
- **Broken config degrades instead of failing** - A config that cannot be read or parsed (including an explicit `--config` path that is missing or a directory) prints one warning line and the banner renders with defaults (environment overrides still apply), exiting 0.

### Fixed

- **Silent in non-interactive SSH sessions** - Shell startup files also run for scp, rsync, sftp, and `ssh host cmd`; a banner on stdout corrupts those transfers. When SSH variables are set, neither stdin nor stdout is a terminal, and stdout is a pipe or socket, sysgreet now prints nothing. Redirecting to a file (`ssh host 'sysgreet > /etc/motd'`) still works. `--force` or `ssh -t` overrides it. The README's shell snippets now include the standard interactive-shell guard, and the `ForceCommand` example, which dropped the client's command and broke scp, sftp, and rsync, is gone.
- **Config backups are never deleted** - Overwriting the config pruned every older backup, so a second overwrite lost the user's original file. All backups are now kept, and two overwrites in the same second no longer share a name.
- **Invalid boolean environment values are ignored** - `SYSGREET_DISPLAY_MEMORY=ture` used to turn the setting off; it now leaves it unchanged.
- **Policy errors name the bad value** - `invalid config policy value "replace" (want prompt, keep, or overwrite)`.
- **Last login was the current session** - It read the list of currently logged-in sessions and picked the newest, which is the shell that just started, so it always said "just now". It now reads the login history (`/var/log/wtmp`) and reports the login before the current session, including in tmux panes and new terminal tabs, which have no history record of their own. It is omitted where no history exists (macOS, Windows, wtmpdb-only systems) instead of being wrong.
- **Disk usage was overstated** - Blocks reserved for root were counted as used, overstating usage by the reserve (5 points on a default ext4 disk, 66 points in one container: 88% shown against 22% in `df`). It now matches `df`, and measures the root filesystem (the writable data volume on macOS, the system drive on Windows) rather than the home directory's.
- **OS name joined the distribution and its family** - "Ubuntu Debian 24.04", "Rocky Rhel", "Darwin Standalone workstation". Linux now uses the distribution's own name from `/etc/os-release` ("Ubuntu 24.04.4 LTS") without repeating the version; macOS shows "macOS 15.0".
- **Primary address was a name-based guess** - A libvirt or CNI bridge could outrank the real Wi-Fi address. The primary is now the address carrying the default route (a route lookup, no packets sent), container and VM bridges are filtered, IPv6-only hosts show their global address, and an interface's aliases no longer fill the other slots.
- **Load had no scale** - Load is now shown against the core count, so 4.03 on 4 cores reads as saturated.
- **`display.hostname: false` did nothing** - It now omits the art.
- **`layout.sections: [header]` sorted sections alphabetically** - It now keeps the default order.
- **Hostname survives a partial system probe failure** - It falls back to `os.Hostname()` instead of rendering "UNKNOWN".
- **SSH clients over dual-stack sshd** - `::ffff:203.0.113.9` now shows as `203.0.113.9`.
- **Art padding** - Fonts that pad with U+2001 left a ragged edge and a blank row under the art; both are trimmed.

### Added

- `SYSGREET_DISABLE=1` silences the banner for a user or host without editing shell startup files. Explicit commands such as `--init-config` and `--list-fonts` still run.
- `--force` prints the banner even in a non-interactive SSH session.
- `--help` now describes the tool and lists the environment overrides.

### Build and release

- **Go 1.26 or later is required to build from source.** Release binaries are built with the latest Go release, so they ship with current standard-library security fixes; v1.2.1 was built with Go 1.22, which has known vulnerabilities reachable from sysgreet.
- **No more cgo warning on `go install` for macOS** - gopsutil v4 dropped the `go-m1cpu` dependency that printed a C compiler warning during install.
- **Reproducible release builds** - The same tag now produces byte-identical binaries (`-trimpath`, commit-based timestamps).
- **Build provenance** - Each release is attested with GitHub's build provenance; verify a download with `gh attestation verify <file> --repo veteranbv/sysgreet`.
- Windows release archives are `.zip`.
- CI runs on Linux, macOS and Windows, adds the race detector and `govulncheck`, pins actions to commit SHAs, and fails if a full banner takes longer than 250ms. Dependabot keeps actions and modules current.

## v1.2.1

### Fixed

- **`--version` tells the truth for `go install` builds** - Binaries built outside GoReleaser reported `dev (commit: none, built: unknown)`; they now resolve the module version and VCS metadata from Go's embedded build info. GoReleaser-injected values still take precedence.

## v1.2.0

_Also tagged as v1.1.0. Both tags point at the same commit and ship identical builds._

### Added

- **Width-aware rendering** - Sysgreet now detects the terminal width and guarantees the banner never wraps mid-glyph. When the configured font is too wide it steps down gracefully: drop the domain from the hostname (the full name moves to an info line), try a narrower font, and finally render a clean single-line ruled header. Narrow tmux panes and phone SSH sessions stay readable.
- **`Small` font** - A narrower FIGlet font (from the standard figlet distribution) embedded as the last art step before the plain-header fallback.
- **Truecolor gradients** - On terminals advertising `COLORTERM=truecolor`, gradient stops are interpolated into a smooth 24-bit fade. 16-color terminals keep the existing per-line cycling.
- **`--json` flag** - Emit the banner as structured JSON for scripting (section data includes raw percentages for thresholding in pipelines). Never prompts for bootstrap.
- **New flags** - `--font` (per-run font override), `--width` (assume a terminal width), `--no-color`, `--config` (explicit config path), `--list-fonts`.
- **`layout.max_width`** - Config key (and `SYSGREET_LAYOUT_MAX_WIDTH`) to cap banner width below the detected terminal size.
- **Windows legacy console support** - Virtual terminal processing is enabled before writing escapes; when the console refuses, output falls back to plain text instead of printing raw escape codes.

### Fixed

- **`NO_COLOR` now covers the whole banner** - Previously the hostname art kept its gradient with `NO_COLOR` set; escape sequences are now fully suppressed, including when output is piped or `TERM=dumb`.
- **Piped output is plain** - `sysgreet > motd.txt` no longer embeds ANSI codes; color is keyed off whether stdout is a terminal.
- **`--text` and `--demo` honor your config** - Both modes previously ignored the config file, so custom fonts and gradients silently didn't apply.
- **Compact mode is actually compact** - `layout.compact` now emits a true single line using the plain hostname instead of embedding the multi-line art.
- **Unknown fonts fall back deterministically** - A typo in `ascii.font` now falls back to the default font (logged under `SYSGREET_DEBUG`) instead of picking a random font every login.
- **Long body lines clip cleanly** - Info lines that exceed the terminal width are truncated with an ellipsis instead of wrapping.

### Changed

- **Collectors run concurrently** - All five collectors gather in parallel under a shared 250 ms deadline, so a slow metric source can never hang a login. Windows logins no longer pay the 100 ms CPU sample serially.
- **One color palette** - The ANSI color tables previously duplicated (and drifted) across packages now live in a single `internal/terminal` package alongside width and capability detection.

## v0.9.1

### Added

- **Gradient color support** - Banner lines can cycle through color gradients (default: brightblue → blue → cyan → brightcyan → white)
- **6 new Unicode block fonts** - ANSI Regular, ANSI Shadow, Block, Blocks, DOS Rebel, Basic for compact, professional banners
- **`--demo` flag** - Display 'SYSGREET' banner with realistic fake data, perfect for screenshots and demos
- **`--text` flag** - Render custom text as ASCII art (e.g., `--text "Production DB"`)
- **Visual padding** - Added blank line before banner output for better aesthetics

### Changed

- **Default font** - Changed from `slant` to `ANSI Regular` (compact Unicode blocks)
- **Default colors** - Now uses gradient instead of single random color
- **Banner style** - Unicode block characters (█) for tighter, more readable output
- **Bootstrap message** - Updated to reflect new defaults (ANSI Regular font with gradient)

### Documentation

- Updated README.md with hero image and demo screenshot
- Updated all example configs to show gradient configuration
- Documented all 8 available fonts in docs/examples/fonts.md
- Added special modes section to README (demo, text, disable)
- Updated quickstart guide with gradient and new flag examples

## v0.1.0

- Initial cross-platform sysgreet banner implementation
- Embedded FIGlet fonts with ASCII-art hostname rendering
- System, network, and resource collectors with graceful degradation
- YAML/TOML configuration support with optional monochrome mode
- GoReleaser pipeline and GitHub Actions release workflow
