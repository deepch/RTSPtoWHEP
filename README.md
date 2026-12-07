**English** · [Русский](README.ru.md)

# RTSPtoWHEP

Watch RTSP cameras over WHEP. One small Go binary, no ffmpeg, no GStreamer,
no transcoding: H.264 from the camera goes to the player as is, with
sub-second latency.

[WHEP](https://datatracker.ietf.org/doc/draft-ietf-wish-whep/) is WebRTC
playback over plain HTTP: the player POSTs an SDP offer and gets the SDP
answer back, no websocket and no custom signalling. Every camera is a WHEP
URL that any WHEP player can open, and the built-in web UI plays them in a
browser.

> For a WebRTC player with its own signalling see
> [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC); for HLS, MSE and a
> REST API see [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb).

<p align="center">
  <img src="doc/img/desktop-player.jpg" alt="Player in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-player.jpg" alt="Player on a phone" width="22%">
</p>

- **Standard WHEP.** `POST /whep/{name}` with `application/sdp`, `201
  Created` with the answer and a `Location`, `DELETE` to hang up. Bearer
  token when configured.
- **Instant start.** Always-on cameras keep their last GOP, so a new
  viewer gets a picture in a fraction of a second.
- **H.264** video, **G.711 and Opus** audio, passed through without
  transcoding. RTSP over TCP, UDP or TLS.
- **Grid, embed, mobile.** All cameras on one page, a bare player for
  iframes, a layout that works on phones.
- **Small.** One static binary with the UI inside, no cgo, no ffmpeg.

| Guide | Architecture | API |
|---|---|---|
| [install, network recipes, players, troubleshooting](doc/guide.md) | [data flow, a session's life, timeouts](doc/architecture.md) | [WHEP endpoint with examples](doc/api.md) |

## Quick start

Requires Go 1.25 or newer.

```bash
git clone https://github.com/deepch/RTSPtoWHEP
cd RTSPtoWHEP
# put your camera URL into config.json
go run .
```

Open <http://127.0.0.1:8083> to watch in the browser, or give a WHEP player
the camera's URL:

```
http://127.0.0.1:8083/whep/cam1
```

The web UI is embedded into the binary, so a built binary runs from any
directory:

```bash
CGO_ENABLED=0 go build -o rtsptowhep .
./rtsptowhep -config /etc/rtsptowhep.json
```

Docker:

```bash
docker build -t rtsptowhep .
docker run --network host -v $PWD/config.json:/app/config.json rtsptowhep
```

WebRTC media goes over UDP ports picked at runtime, so with Docker use
`--network host`, or fix a range with `webrtc_port_min`/`webrtc_port_max`,
publish it (`-p 50000-50100:50000-50100/udp`) and put the host's IP into
`ice_candidates`.

<p align="center">
  <img src="doc/img/desktop-grid.jpg" alt="All cameras on one page" width="74%">
</p>

## How it works

```mermaid
flowchart LR
    cam["camera"] -- "RTSP" --> relay["av/relay<br/>one session per camera"]
    relay --> gop[("GOP cache")]
    gop --> s1["WHEP session"] -- "SRTP" --> p1["browser"]
    gop --> s2["WHEP session"] -- "SRTP" --> p2["WHEP player"]
```

1. The player sends its SDP offer to `POST /whep/{name}`. This starts an
   on-demand stream and waits for its codecs (for H.264, until SPS and PPS
   are known).
2. The server answers `201 Created` with the SDP answer and a `Location`.
   Once the peer is connected it subscribes a viewer to the stream and
   starts copying packets into the WebRTC peer.
3. A viewer of an always-on stream starts at the newest key frame (the
   stream keeps its last GOP), so the picture shows at once; an on-demand
   stream starts at the next key frame. A viewer that falls behind loses
   packets and resumes at the next key frame, so it never shows a broken
   picture and never slows down other viewers.
4. `DELETE` on the `Location`, or a peer that goes away, closes the session
   and releases the viewer. An on-demand stream disconnects from the camera
   when it has had no viewers for 20 s; an always-on stream reconnects
   forever.

[doc/architecture.md](doc/architecture.md) has the sequence and lifecycle
diagrams.

The code is two packages and two vdk packages:

| Package | Job |
|---|---|
| `internal/config` | `config.json`: parse, defaults, validation |
| `internal/server` | pages, the WHEP endpoint, `max_viewers`, stream → WHEP viewer |
| vdk `av/relay` | RTSP sessions (vdk `format/rtsp`), reconnects, fan-out to viewers |
| vdk `format/whep` | WHEP sessions: offer/answer, `Location`, `DELETE`, token, WebRTC peers |

`main.go` wires them together and handles flags and shutdown.

## Configuration

```json
{
  "server": {
    "http_port": ":8083",
    "token": "",
    "ice_servers": [],
    "ice_username": "",
    "ice_credential": "",
    "ice_candidates": [],
    "webrtc_port_min": 0,
    "webrtc_port_max": 0
  },
  "streams": {
    "cam1": {
      "url": "rtsp://admin:admin@192.168.1.10:554/Streaming/Channels/101",
      "on_demand": true,
      "disable_audio": false
    }
  }
}
```

The key under `streams` is the name in the URL: `cam1` plays at
`/whep/cam1` and `/stream/player/cam1`.

| Key | Meaning |
|---|---|
| `http_port` | listen address, `:8083` or `127.0.0.1:8083` |
| `token` | Bearer token for `/whep/`; empty means no auth. Open the web UI once with `?token=...` and the browser remembers it |
| `ice_servers` | STUN/TURN URLs. They are used by the server **and** sent to the web player. `stun:stun.l.google.com:19302` is always added |
| `ice_username`, `ice_credential` | TURN credentials |
| `no_default_stun` | `true` leaves out the Google STUN server, e.g. on a LAN without internet |
| `ice_candidates` | public IPs to announce (Docker bridge, cloud VM, 1:1 NAT) |
| `webrtc_port_min`, `webrtc_port_max` | UDP port range for media, both or none, min < max |
| `url` | `rtsp://` or `rtsps://` URL. Percent-encode special characters in the password (`@` → `%40`) |
| `on_demand` | connect to the camera only while somebody watches |
| `disable_audio` | do not set up the audio track |
| `max_viewers` | players watching at once, 0 for no limit; more get 503 |
| `udp` | ask the camera for RTP over UDP instead of TCP |
| `insecure_tls` | `rtsps://`: accept the camera's self-signed certificate |
| `debug` | log the RTSP dialogue |

Unknown keys are reported at start-up. Without a config file the server
starts with flags: `-listen :8083 -udp_min 50000 -udp_max 50100
-ice_server stun:... -token secret`. `-config path` selects the file.

## HTTP API

| Request | Answer |
|---|---|
| `POST /whep/{name}`, `Content-Type: application/sdp` | `201 Created`, SDP answer, `Location: /whep/{name}/{session}` |
| `DELETE /whep/{name}/{session}` | `200`, the session is closed |
| `PATCH /whep/...` | `405`: trickle ICE is not supported, send the offer with its candidates |
| `GET /` | redirect to the first stream's player |
| `GET /stream/player/{name}` | player page; `?embed=1` is the bare player for an `<iframe>` |
| `GET /grid` | every camera on one page; `?streams=a,b` picks some |

Errors: 401 wrong token, 404 unknown stream, 406 no playable track, 415
body is not `application/sdp`, 503 camera not reachable or `max_viewers`
reached. Details, curl and JavaScript examples: [doc/api.md](doc/api.md).

## Limitations

- **Codecs.** Video: H.264. Audio: PCMA (G.711 A-law), PCMU (G.711
  µ-law), Opus. AAC and H.265 are skipped: a camera with H.264 + AAC plays
  without sound, and its audio is answered inactive so the player does not
  wait for it. Switch the camera to H.264 and G.711.
- **H.264 profile.** Browsers decode 4:2:0 only; encode without B-frames
  (`-profile:v baseline -bf 0 -pix_fmt yuv420p` in ffmpeg).
- **Non-trickle ICE.** The answer carries the server's candidates, gathered
  within 2 s; the offer must carry the player's. WHEP players and the
  built-in UI do that.
- **Network.** WebRTC needs a UDP path between the player and the server.
  Over the internet, behind NAT or in Docker you need STUN, often TURN, or
  a forwarded port range plus the public IP in `ice_candidates`.
- **TURN credentials** from `ice_servers` are sent to the web player, as in
  RTSPtoWebRTC; the token protects `/whep/` only.

## Development

```bash
go test -race ./...
```

The tests run a real pion WebRTC client through the WHEP endpoint: offer,
answer, H.264 and G.711 packets, `DELETE`, the token, `max_viewers`, AAC.

## License

MIT. Authors: [deepch](https://github.com/deepch) (streaming),
[vdalex25](https://github.com/vdalex25) (web UI, from RTSPtoWebRTC).
