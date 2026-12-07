# Architecture

How RTSPtoWHEP turns one RTSP session per camera into any number of WHEP
sessions. For setup see the [guide](guide.md), for the HTTP endpoints the
[API reference](api.md).

- [The big picture](#the-big-picture)
- [Packages](#packages)
- [Starting playback](#starting-playback)
- [Stream lifecycle](#stream-lifecycle)
- [A session's life](#a-sessions-life)
- [Timeouts](#timeouts)

## The big picture

```mermaid
flowchart LR
    subgraph cams["Cameras"]
        direction TB
        c1["IP camera<br/>H.264<br/>G.711 / Opus"]
        c2["NVR or<br/>RTSP server"]
    end

    subgraph srv["rtsptowhep: one Go binary"]
        direction LR
        relay["av/relay<br/>one RTSP session<br/>per stream"]
        q[("GOP cache<br/>vdk av/pubsub")]
        w1["WHEP session<br/>webrtcv4 peer"]
        w2["WHEP session<br/>webrtcv4 peer"]
        w3["WHEP session<br/>webrtcv4 peer"]
        relay --> q
        q --> w1
        q --> w2
        q --> w3
    end

    subgraph players["Players"]
        direction TB
        b1["browser<br/>built-in UI"]
        b2["phone"]
        b3["any WHEP<br/>player"]
    end

    c1 -- "RTSP" --> relay
    c2 -- "RTSP / RTSPS" --> relay
    w1 -- "SRTP" --> b1
    w2 -- "SRTP" --> b2
    w3 -- "SRTP" --> b3
```

Signalling (the SDP offer and answer) is one HTTP request per session, see
[Starting playback](#starting-playback). The server never decodes or
re-encodes video. Each RTP packet from the camera is depacketized into a
whole frame (access unit), kept in a small per-stream buffer and packetized
again for every player. CPU use is dominated by SRTP encryption, which is
per player.

## Packages

| Package | Job |
|---|---|
| `main.go` | flags, config, wiring, shutdown |
| `internal/config` | `config.json`: parse, defaults, validation, warnings for unknown keys |
| `internal/server` | player pages, `/whep/` mount, `max_viewers`, the relay viewer as an `av.DemuxCloser` |
| vdk `av/relay` | one RTSP session per stream (vdk `format/rtsp`), reconnects, on-demand start and stop, fan-out |
| vdk `format/whep` | the WHEP endpoint: `POST`/`DELETE`, `Location`, Bearer token, CORS, one `webrtcv4` peer per session |

The server package does not touch WebRTC itself. It hands vdk
`format/whep` an `Open(name)` function; `whep` asks it for a stream's
codecs when an offer arrives and reads packets from it once the peer is
connected.

## Starting playback

```mermaid
sequenceDiagram
    participant P as Player
    participant W as format/whep
    participant S as internal/server
    participant R as av/relay
    participant C as Camera

    P->>W: POST /whep/cam1 (application/sdp offer)
    W->>S: Open("cam1")
    S->>R: Codecs(ctx)
    R->>C: RTSP DESCRIBE / SETUP / PLAY (on-demand)
    C-->>R: SPS, PPS
    R-->>S: codecs
    S-->>W: viewer
    W->>W: answer: H.264, G.711/Opus tracks, ICE candidates (≤ 2 s)
    W-->>P: 201 Created, answer, Location: /whep/cam1/{id}
    P->>W: ICE + DTLS
    W->>S: ReadPacket (first one subscribes)
    R-->>W: newest key frame, then live packets
    W-->>P: SRTP
```

Offered tracks the stream cannot fill (AAC audio, or a camera without
audio) are answered `inactive`, so the player does not wait for them.

## Stream lifecycle

`av/relay` runs one worker per stream.

- **Always-on** (`on_demand: false`): connects at start-up, reconnects
  forever after an error or 20 s of silence, keeps the last GOP so a new
  viewer starts at once.
- **On-demand** (`on_demand: true`): connects when the first offer arrives,
  disconnects 20 s after the last viewer left. A new viewer waits for the
  next key frame.

## A session's life

1. `POST` creates the session and the peer. If the player does not connect
   within 30 s the session is closed.
2. Once connected, the session subscribes to the stream and sends packets.
   A slow player skips to the next key frame instead of slowing the stream.
3. The session ends on `DELETE`, when the peer fails or closes, or when
   the stream sent nothing for 30 s. The relay viewer and the `max_viewers`
   slot are released.
4. A `DELETE` that arrives after the peer already closed still gets `200`
   for 30 s, so a player that closes first and hangs up second sees no
   error.

## Timeouts

| What | How long | Where |
|---|---|---|
| codecs of an on-demand stream for an offer | 10 s | `internal/server` |
| ICE candidates in the answer | 2 s | vdk `format/whep` |
| player connects after the answer | 30 s | vdk `format/webrtcv4` |
| no packets for a session | 30 s | `internal/server` |
| on-demand stream without viewers | 20 s | vdk `av/relay` |
| camera silent before reconnect | 20 s | vdk `av/relay` |
