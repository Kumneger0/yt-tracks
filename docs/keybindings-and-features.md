# `yt-tracks` Reference: Prerequisites, Commands & Keybindings

---

## 1. Prerequisites

Before running `yt-tracks`, ensure the following system tools are installed:

- **`yt-dlp`**: Required for extracting and fetching YouTube Music audio stream URLs. Standard `yt-dlp` configuration files and plugins are loaded natively; if the initial call fails, `yt-tracks` retries with `--ignore-config` (which drops config-file flags such as `--proxy` — use `HTTP_PROXY`/`HTTPS_PROXY` environment variables if proxy routing must also apply to fallback).
- **`ffmpeg`**: Required for decoding and playing audio streams.

Install both using your OS package manager:

- **Ubuntu / Debian**: `sudo apt install ffmpeg yt-dlp`
- **Arch Linux**: `sudo pacman -S ffmpeg yt-dlp`
- **Fedora**: `sudo dnf install ffmpeg yt-dlp`
- **macOS**: `brew install ffmpeg yt-dlp`
- **Windows**: `winget install ffmpeg yt-dlp` or `scoop install ffmpeg yt-dlp`

---

## 2. CLI Commands & Subcommands

| Command | Purpose |
| --- | --- |
| `yt-tracks` | Launch the interactive terminal user interface. |
| `yt-tracks play "<query or YouTube URL>"` | Launch and immediately play the top matching track, YouTube/YouTube Music video, playlist, or album URL. |
| `yt-tracks setup` | Extract and verify the embedded local backend runtime in advance (also available via `--setup`). |
| `yt-tracks extract-cookies` | Automatically extract YouTube Music cookies from supported browsers (`chrome`, `brave`, `chromium`, `edge`, `firefox`, `safari`, `opera`), verify via API, and store locally. Supports optional `-b, --browser <name>` to target a specific browser. |
| `yt-tracks version` | Print application version. |
| `yt-tracks log` | Print `yt-tracks.log` only (inspect `yt-dlp-error.log` and `ffstderr.log` directly for subprocess diagnostics). |

### Active Flags & Environment Variables

| Option | Purpose |
| --- | --- |
| `--setup` | Extract and verify the embedded local backend runtime without starting the TUI. |
| `-d`, `--debug-dir <path>` | Override the directory where `yt-tracks.log`, `yt-dlp-error.log`, and `ffstderr.log` are written. |
| `YT_TRACKS_YTDLP_VERBOSE=1` | Enable `yt-dlp -v` verbose output in `yt-dlp-error.log` for troubleshooting stream extraction. |

---

## 3. Interactive TUI Keybindings

### Navigation & Focus

| Key | Context | Action |
| --- | --- | --- |
| `Tab` | Global | Cycle focus forward (Sidebar &rarr; Main View &rarr; Queue &rarr; Player) |
| `Shift + Tab` | Global | Cycle focus backward |
| `Ctrl + k` | Global | Jump directly to Search Bar focus |
| `f` / `F` / `1`-`6` | Search Results | Cycle or jump between search filter tabs (`All`, `Songs`, `Albums`, `Artists`, `Playlists`, `Podcasts`) |
| `Ctrl + f` | Search Bar / Results | Cycle search filter tab |
| `/` | Main View / Queue / Related | Quick fuzzy-filter the current list (by title or artist/description) |
| `j` / `Down` | List / Lyrics | Navigate list item down / Scroll lyrics down |
| `k` / `Up` | List / Lyrics | Navigate list item up / Scroll lyrics up |
| `Enter` | Main View | Play selected track or open album / playlist / section |
| `Backspace` | Main View / Queue / Player | Step back through navigation history (album / playlist / artist &rarr; previous view) |
| `Esc` | Filter / Nav / Search / Modals | Clear active filter, step back in navigation history, unfocus search bar (returns focus to sidebar), or close active modal |
| `?` | Global (Non-Input) | Toggle keyboard shortcuts help overlay |

### Queue, Playlist & Track Management

| Key | Context | Action |
| --- | --- | --- |
| `a` | Main View / Related | Add selected track to queue (works in Playlists, Albums, Search, Home sections, and Related list) |
| `r` | Queue List | Remove highlighted track from the queue |
| `Ctrl + q` | Queue Column | Toggle right column view mode (Queue List vs Related Tracks) |
| `Ctrl + t` | Global | Open Create New Playlist modal (`Tab`/`↑`/`↓` switch fields, `Space`/`←`/`→` select privacy, `Enter` submit) |
| `Ctrl + p` | Track Focused / Selected | Open Manage Playlist modal (`j`/`k` or `↑`/`↓` select playlist, `Enter`/`a` add, `r` remove) |
| `l` | Global | Toggle Like (`♥`) or Unlike (`♡`) for current track |

### Playback & Media Controls

| Key | Context | Action |
| --- | --- | --- |
| `Space` | Global (Non-Input) | Play / Pause current track |
| `n` | Player Focused | Skip to next track (Queue &rarr; Context &rarr; History) |
| `b` | Player Focused | Skip to previous track from history |
| `+` / `=` | Global (Non-Input) | Increase playback volume by 5% (unmutes if muted) |
| `-` | Global (Non-Input) | Decrease playback volume by 5% |
| `m` | Global (Non-Input) | Toggle mute / unmute playback volume |
| `s` | Global (Non-Input) | Toggle shuffle for the current playback context (queued tracks still play first) |
| `r` | Global (Non-Input, outside Queue List) | Cycle repeat mode: Off &rarr; All &rarr; One (`r` in Queue List still removes the highlighted track) |
| `←` / `→` | Global (Non-Input) | Seek backward / forward 10 seconds |
| `Shift + ←` / `Shift + →` | Global (Non-Input) | Seek backward / forward 30 seconds |
| `Ctrl + l` | Global | Toggle Synced Lyrics View overlay (supports mouse wheel & `j`/`k` scrolling) |
| `q` / `Ctrl + c` | Non-Input | Quit `yt-tracks` cleanly |

---

## 4. Configuration, Cache & State Files

Credentials extracted via `yt-tracks extract-cookies` (`browser.json`, plus Netscape `cookie.txt` generated for `yt-dlp`) and optional `config.json` (`{ "debug-dir": "/path/to/logs" }`) are stored in your config directory:
- **Linux**: `~/.config/yt-tracks/` (`$XDG_CONFIG_HOME/yt-tracks/`)
- **macOS**: `~/Library/Application Support/yt-tracks/`
- **Windows**: `%APPDATA%\yt-tracks\`

Logs are written to your state directory by default (or to the directory set via `--debug-dir` / `config.json` `debug-dir` on any platform). `yt-tracks log` prints only `yt-tracks.log`; inspect `yt-dlp-error.log` and `ffstderr.log` directly in that directory for subprocess diagnostics:
- **Linux**: `~/.local/state/yt-tracks/logs/` (`$XDG_STATE_HOME/yt-tracks/logs/`)
- **macOS**: `~/Library/State/yt-tracks/logs/`
- **Windows**: `%APPDATA%\yt-tracks\logs\`

Session state (`session.json`) is also stored in your state directory (Linux `~/.local/state/yt-tracks/session.json`, macOS `~/Library/State/yt-tracks/session.json`, Windows `%APPDATA%\yt-tracks\session.json`). It persists volume, mute, shuffle, repeat mode, and the last played lofi station (used as the default station when running `yt-tracks lofi-stream` without arguments).

The extracted standalone local backend runtime is cached in your user cache directory:
- **Linux**: `~/.cache/yt-tracks/` (`$XDG_CACHE_HOME/yt-tracks/`)
- **macOS**: `~/Library/Caches/yt-tracks/`
- **Windows**: `%LOCALAPPDATA%\yt-tracks\`
