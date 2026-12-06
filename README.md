**English** · [Русский](README.ru.md)

# RTSPtoWHEP

Serve RTSP cameras over WHEP. One Go binary, no ffmpeg, no GStreamer, no
transcoding: H.264 and G.711/Opus go from the camera to the player as is.

[WHEP](https://datatracker.ietf.org/doc/draft-ietf-wish-whep/) is WebRTC
playback over plain HTTP: the player POSTs an SDP offer and gets the SDP
answer back. Any WHEP player works: the page built into this server,
GStreamer `whepsrc`, or a few lines of JavaScript.

> For a full web UI see [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC);
> for HLS, MSE and a REST API see [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb).

## Quick start

Requires Go 1.25 or newer.

```bash
git clone https://github.com/deepch/RTSPtoWHEP
cd RTSPtoWHEP
# put your camera URL into config.json
go run .
```

Open <http://127.0.0.1:8083> to watch every camera in the browser. Each
camera is a WHEP endpoint:

```
http://127.0.0.1:8083/whep/cam1
```

Paste that URL into any WHEP player. If `token` is set, the player sends
it as `Authorization: Bearer <token>`.

Build and Docker:

```bash
CGO_ENABLED=0 go build -o rtsptowhep .
./rtsptowhep -config /etc/rtsptowhep.json

docker build -t rtsptowhep .
docker run --network host -v $PWD/config.json:/app/config.json rtsptowhep
```

## Add a camera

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
`/whep/cam1`. Restart the server after editing the file.

| Key | Meaning |
|---|---|
| `http_port` | listen address, `:8083` or `127.0.0.1:8083` |
| `token` | Bearer token for the WHEP endpoints; empty means no auth |
| `ice_servers` | extra STUN/TURN URLs. `stun:stun.l.google.com:19302` is always used unless `no_default_stun` is `true` |
| `ice_username`, `ice_credential` | TURN credentials |
| `ice_candidates` | public IPs to announce (Docker bridge, cloud VM, 1:1 NAT) |
| `webrtc_port_min`, `webrtc_port_max` | UDP port range for media, both or none |
| `url` | `rtsp://` or `rtsps://`; percent-encode special characters in the password (`@` → `%40`) |
| `on_demand` | connect to the camera only while somebody watches |
| `disable_audio` | do not set up the audio track |
| `max_viewers` | viewers at once, 0 for no limit |
| `udp` | ask the camera for RTP over UDP instead of TCP |
| `insecure_tls` | `rtsps://`: accept a self-signed certificate |
| `debug` | log the RTSP dialogue |

Unknown keys stop the server at start-up, so a typo does not go unnoticed.

## WHEP API

| Request | Answer |
|---|---|
| `POST /whep/{name}`, `Content-Type: application/sdp`, body = SDP offer | `201 Created`, SDP answer, `Location: /whep/{name}/{session}` |
| `DELETE /whep/{name}/{session}` | `200`, the session is closed |
| `PATCH` | `405`: trickle ICE is not supported; send the offer with its candidates |
| `GET /` | player page for every camera; `/?stream=cam1` for one |
| `GET /streams` | stream names as JSON |

Errors: 401 wrong token, 404 unknown stream, 406 no playable track (AAC
only, H.265), 415 body is not `application/sdp`, 503 camera not reachable.
More, with curl and JavaScript examples: [doc/api.md](doc/api.md).

## How it works

```
camera ──RTSP──▶ relay (one session per camera, GOP cache) ──▶ WHEP session ──WebRTC──▶ player
```

The server reads each camera with vdk
[`format/rtsp`](https://github.com/deepch/vdk/tree/master/format/rtsp)
through [`av/relay`](https://github.com/deepch/vdk/tree/master/av/relay),
and serves viewers with
[`format/whep`](https://github.com/deepch/vdk/tree/master/format/whep).
A new viewer starts at the cached key frame of an always-on camera, so the
picture shows at once.

## Limitations

- **Codecs.** Video: H.264. Audio: PCMA, PCMU (G.711, 8 kHz), Opus. AAC
  and H.265 are skipped; a camera with H.264 + AAC plays without sound.
- **Non-trickle ICE.** The answer carries the server's candidates, the
  offer must carry the player's. Every WHEP player does that.
- **Network.** WebRTC needs a UDP path from the player to the server. Over
  the internet or in Docker use `webrtc_port_min`/`webrtc_port_max`, forward
  or publish those ports and put the public IP into `ice_candidates`, or
  add a TURN server.

## Development

```bash
go test -race ./...
```

The test runs a real pion WebRTC client through the WHEP endpoint.

## License

MIT.
