# Changelog

All notable changes to **Echo Music Desktop** are documented in this file.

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
