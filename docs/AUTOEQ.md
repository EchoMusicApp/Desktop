# AutoEq

AutoEq lets you search the public [AutoEq](https://github.com/jaakkopasanen/AutoEq)
measurement index and apply a headphone correction to the ten-band equaliser.

Open it from **Settings → Playback & Sound → AutoEq**.

## How it works

- The `INDEX.md` file is downloaded once and cached for seven days in
  `Echo Music AutoEQ Cache`. Searching is local and instant over name, author
  and measurement source.
- Applying a profile downloads its `ParametricEQ.txt`. Each filter is mapped
  to the nearest equaliser frequency (31 Hz … 16 kHz), clamped to ±12 dB and
  applied immediately.
- The five Android "Axion" presets are available without a network request.
- The applied profile name is saved in settings alongside the bands, so the
  correction survives a restart.

## Limits

- The index is fetched from GitHub raw content; offline use works only with a
  previously cached index or the built-in presets.
- The parametric-to-ten-band mapping uses linear distance, as in the Flutter
  app, so very narrow filters are approximate.
- No preview buffer is provided: applying a profile changes playback
  immediately.
