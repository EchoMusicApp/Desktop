# Changelog

All notable changes to **Echo Music Desktop** are documented in this file.

## [1.1.1] - 2026-12-16

### Features
- **Background `yt-dlp` Auto-Update & System Override** (#61, #80): Automatically checks for newer `yt-dlp` releases on startup and updates silently in the background; shows **Update yt-dlp** in **Settings → About & Support** when an update is available, adds a **Prefer system yt-dlp** toggle, and increases the tool version lookup timeout so macOS `yt-dlp` never reports `unknown`.
- **Lyrics Sync Offset & Video Title Cleanup**: Strips video tags (`(Official Video)`, `[4K]`, etc.) during lyrics lookup on video tracks and adds real-time `-0.5s` / `+0.5s` lyrics sync offset controls in the lyrics bar.
- **Brave Origin Cookie Import** (#71): Added **Brave Origin** browser discovery and cookie import paths on Linux, macOS, and Windows.
- **Arch Linux AUR Packaging** (#76): Added `packaging/aur/PKGBUILD` for `echo-music`.

### Fixes
- **Audio Buffering & Glitches** (#60, #73, #77): Set `oto.NewContextOptions.BufferSize` to `150ms` in `player.openOto` to prevent audio underruns and micro-stutters during CPU/UI spikes.
- **Keep Machine Awake While Playing** (#69, PR #84): Held a `KeepRunning` power request during active playback and released it on pause or queue completion.
- **Echo Connect Pairing, LAN Discovery & Synced Lyrics** (#72, PR #41): Improved mDNS interface selection and virtual/VPN adapter filtering, surfaced pairing reachability errors, and synced lyrics with the active remote peer's `PositionMs` and track changes.
- **Add-on Stream Hedged Piece Racing** (PR #62): Added hedged racing requests, a 30s first-byte allowance, 2 MB pieces, and 4 MB next-track prefetch in `internal/addonstream` to prevent mid-song stalls.
- **Detail Loading Skeleton**: Removed the duplicate hero placeholder block below the real hero header in `detailSkeleton`.
- **Settings UI Polish**: Removed the squarish icon container background in `settingsCard` and gave every Settings section a distinct icon (including the official Last.fm logo for **Last.fm** and robot icon for **AI Control**).
- **CI & Tests**: Updated Settings UI tests for categorized tabs (`go test ./...` passes) and optimized macOS `ffmpeg` setup in CI.

## [1.1.0] - 2026-12-06

### Features
- **Extensions & Lossless Audio Add-ons** (#55, #58): Added **Settings → Extensions** with Android-compatible audio add-on support, local stream downloading (`internal/addonstream`), and 30-second read-ahead buffering (#57) for smooth lossless/high-bitrate playback.
- **Audio Quality, Loudness Preset & Codec Badge** (#56): Added **Auto / Low / Medium / High / Lossless / Opus** quality selection, loudness presets, and an optional **Show codec on player** badge.
- **Android-Parity 10-Band Equalizer** (#54): Switched to 0 dB preamp with a soft limiter (`tanh` knee at -1 dBFS) and `Q = 1.41` to match the Android equalizer without volume drop.
- **Custom Last.fm API Credentials** (#32): Exposed Last.fm scrobbling under **Settings → Account** with encrypted custom API key/secret storage (`secretfile`).
- **GitHub Contributors Card**: Added a **Contributors** section at the top of **Settings → About & Support** displaying GitHub avatars, usernames, and commit counts.
- **Now Playing Search Bar**: Added an aligned search bar to the **Now playing** header with neutral `SurfaceContainerHigh` styling.
- **Audio Output Device Icons**: Distinguished AirPods/headphones/Bluetooth headsets, speakers, and computers in the audio output menu and pill button.

### Fixes
- **Windows Terminal Popup** (#7, #53): Added `CREATE_NO_WINDOW` (`0x08000000`) and routed `adb` commands through `proc.Command` so helper processes (`ffmpeg`, `yt-dlp`, `adb`, `taskkill`) never flash CMD/Windows Terminal windows.
- **macOS & Cross-Platform Icons** (#8, #29): Added `assets/AppIcon.icns` with macOS squircle padding while keeping full-bleed `resources/icon.png` for Windows/Linux.
- **Podcasts Browsing Fallback** (#30): Added Home Podcasts chip, library, and search fallbacks when `FEmusic_podcasts` returns HTTP 404.
- **Lyrics Sync & Mini Player** (#19): Reloaded full-screen lyrics on track change, isolated menu bar mini-player scroll/follow state from the main window, and refined compact mini-player typography/fade.
- **Add-on Stream Duration**: Propagated matched add-on track duration (with YouTube fallback) so timeline scrubbing works on `AAC · High` and add-on streams.
- **Settings Scroll Panic**: Sized `settingsScrolls` dynamically to `len(settingsCategories)` so selecting **About & Support** never panics.
- **UI Polish**: Centered empty page states (`No downloads yet`, etc.) vertically and horizontally; localized local device labels (`This Mac` / `This PC` / `This computer`, #28).
- **Linux Packaging** (#25): Fixed 64-bit RPM architecture mapping (`x86_64` / `aarch64`), RPM dependencies, AppImage permissions, and package verification.

## [1.0.1] - 2026-11-28

### Features
- **Echo Connect**: Added 6-digit LAN pairing, account/playlist sync, synced Spotify playlists, playback handoff, and remote control.
- **Redesigned Settings**: Added collapsible category rail, **AI Control (MCP)** section, and Continue Listening podcasts.

### Fixes
- Fixed Windows socket handle types in `internal/lansync`.

## [1.0.0] - 2026-11-25

- First official native Go desktop release for macOS, Windows, and Linux.
