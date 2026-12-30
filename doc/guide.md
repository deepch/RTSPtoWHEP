# User guide

How to install RTSPtoWHEP, add cameras, open them in a WHEP player and get
WebRTC through a network. For the data flow see the
[architecture](architecture.md), for the endpoints the [API](api.md).

- [Install](#install)
- [First run without a camera](#first-run-without-a-camera)
- [Camera URLs](#camera-urls)
- [Players](#players)
- [Network recipes](#network-recipes)
- [Running in production](#running-in-production)
- [Troubleshooting](#troubleshooting)

## Install

### From source

```bash
git clone https://github.com/deepch/RTSPtoWHEP
cd RTSPtoWHEP
CGO_ENABLED=0 go build -o rtsptowhep .
./rtsptowhep -config config.json
```

The binary has the web UI inside and runs from any directory.

### Docker

```bash
docker build -t rtsptowhep .
docker run --network host -v $PWD/config.json:/app/config.json rtsptowhep
```

Without `--network host`, fix the media ports and publish them:

```json
"webrtc_port_min": 50000,
"webrtc_port_max": 50100,
"ice_candidates": ["192.168.1.5"]
```

```bash
docker run -p 8083:8083 -p 50000-50100:50000-50100/udp \
  -v $PWD/config.json:/app/config.json rtsptowhep
```

### Without a config file

When `config.json` does not exist the server starts from flags, with no
streams:

```bash
./rtsptowhep -listen :8083 -udp_min 50000 -udp_max 50100 -token secret
```

## First run without a camera

Publish a test picture with [mediamtx](https://github.com/bluenviron/mediamtx)
and ffmpeg:

```bash
./mediamtx &
ffmpeg -re -f lavfi -i testsrc2=size=1280x720:rate=25 \
  -f lavfi -i sine=frequency=440:sample_rate=8000 \
  -c:v libx264 -profile:v baseline -bf 0 -pix_fmt yuv420p -g 50 -tune zerolatency \
  -c:a pcm_alaw -ar 8000 -ac 1 -f rtsp rtsp://127.0.0.1:8554/test
```

```json
"streams": { "test": { "url": "rtsp://127.0.0.1:8554/test" } }
```

Open <http://127.0.0.1:8083/stream/player/test>.

## Camera URLs

| Vendor | URL |
|---|---|
| Hikvision | `rtsp://camera.example:554/Streaming/Channels/101` (102 for the substream) |
| Dahua | `rtsp://camera.example:554/cam/realmonitor?channel=1&subtype=0` |
| Uniview | `rtsp://camera.example:554/unicast/c1/s0/live` |
| Reolink | `rtsp://camera.example:554/h264Preview_01_main` |
| Axis | `rtsp://camera.example/axis-media/media.amp` |

Percent-encode special characters in the password: `@` → `%40`, `#` →
`%23`. Set the camera to H.264 and G.711 (or no audio): H.265 and AAC are
not sent.

## Players

Every stream is a WHEP endpoint, `http://host:8083/whep/{name}`.

- **The built-in UI**: `/stream/player/{name}`, `/grid` for all cameras. With
  a `token`, open it once with `?token=...`; the browser remembers it.
- **An iframe**: `<iframe src="http://host:8083/stream/player/cam1?embed=1"
  allow="autoplay; fullscreen; picture-in-picture"></iframe>`.
- **Your own page**: about 20 lines of JavaScript, see [api.md](api.md#javascript).
- **GStreamer**: `whepsrc` from gst-plugins-rs.

## Network recipes

### Home LAN

Nothing to set. Host candidates connect directly.

### Watching from the internet

Forward the HTTP port and a UDP range on the router, and announce the
public IP:

```json
"webrtc_port_min": 50000,
"webrtc_port_max": 50100,
"ice_candidates": ["203.0.113.7"]
```

### Mobile networks and strict firewalls

Add a TURN server; the server and the web player both use it:

```json
"ice_servers": ["turn:turn.example.com:3478?transport=udp", "turn:turn.example.com:3478?transport=tcp"],
"ice_username": "user",
"ice_credential": "pass"
```

## Running in production

### systemd

```ini
# /etc/systemd/system/rtsptowhep.service
[Unit]
Description=RTSPtoWHEP
After=network-online.target

[Service]
ExecStart=/usr/local/bin/rtsptowhep -config /etc/rtsptowhep.json
Restart=always
DynamicUser=yes

[Install]
WantedBy=multi-user.target
```

### Behind a reverse proxy

WHEP is plain HTTP, so any proxy works. Pass the `Location` header through
unchanged and do not buffer request bodies:

```nginx
location / {
    proxy_pass http://127.0.0.1:8083;
    proxy_set_header Host $host;
}
```

Media does not go through the proxy: the UDP ports still have to reach the
server.

## Troubleshooting

| Symptom | Cause |
|---|---|
| `401` | `token` set; send `Authorization: Bearer <token>` or open the UI with `?token=` |
| `406` | the camera sends no H.264, G.711 or Opus (H.265 or AAC only) |
| `503` after 10 s | the camera is not reachable; the server log has the RTSP error |
| `connected` but black | the camera sends H.264 with B-frames or 4:2:2; use baseline/main 4:2:0 |
| stuck at `checking` | no UDP path: see [network recipes](#network-recipes) |
| no sound | AAC audio; switch the camera to G.711 |

`"debug": true` on a stream logs the RTSP dialogue.
