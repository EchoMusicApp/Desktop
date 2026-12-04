# Google Cast

Google Cast hands the current song to a Chromecast or Cast-capable TV on the
same network. Enable it under **Settings → Playback & Sound → Google Cast**,
then open **Settings → Google Cast → Open** to scan and connect.

## How it works

- Discovery runs mDNS (`_googlecast._tcp`) and DIAL/SSDP in parallel and
  deduplicates receivers by host.
- The client speaks CastV2 directly: a framed protobuf `CastMessage` protocol
  with CONNECT, PING/PONG, receiver GET_STATUS/LAUNCH (`CC1AD845`) and media
  LOAD/PLAY/PAUSE/STOP/SEEK/SET_VOLUME. It prefers TLS, then plaintext, then
  port 8443.
- A local HTTP relay exposes the already-resolved audio URL to the receiver
  with Range passthrough. YouTube identity stays on the desktop; the receiver
  only receives a plain LAN URL. The relay is created only when a receiver is
  connected and is closed on disconnect, on shutdown or when the setting is
  turned off — no LAN listener runs while Cast is idle.
- Connecting pauses local playback so there is no double audio. The receiver
  gets the track title, artist, artwork URL and duration.

## Security notes

- The first connection attempt accepts any TLS certificate, matching the
  Flutter implementation. This is required by some receivers but weakens
  verification on the local network.
- The LAN relay has no authentication: any host that can reach the port can
  request the current audio URL. There is no automatic always-on relay; its
  lifetime is limited to the active Cast session.

## Limits

- The receiver must be reachable on the local network; firewalls and VPNs can
  block mDNS/SSDP or port 8009.
- No timeline polling or seek UI is provided; volume changes are sent but the
  slider is not bound to live receiver state.
- Some TVs acknowledge LOAD with an empty response; the client polls
  MEDIA_STATUS for up to two seconds before reporting failure.
