# WHEP API

The player pages (`/`, `/stream/player/{name}`, `/grid`) are described in
the [guide](guide.md#players); this page is the WHEP endpoint.

Every stream in `config.json` is a WHEP endpoint at `/whep/{name}`. The
server only sends media; the player only receives.

## Start a session

```
POST /whep/cam1
Content-Type: application/sdp
Authorization: Bearer <token>      (only if "token" is set)

v=0
o=- ...
(SDP offer with recvonly video and audio, candidates included)
```

```
HTTP/1.1 201 Created
Content-Type: application/sdp
Location: /whep/cam1/5c0b6a3e9f4d4e1fb1c2a7d80e93f611
Link: <stun:stun.l.google.com:19302>; rel="ice-server"

v=0
o=- ...
(SDP answer with the server's candidates)
```

The answer has one sendonly track per playable camera track: H.264 video,
PCMA/PCMU/Opus audio. An offered track the camera does not have, or that
cannot be sent (AAC, H.265), is answered `a=inactive`, so the player does
not wait for it. The player needs no data channel.

## Stop a session

```
DELETE /whep/cam1/5c0b6a3e9f4d4e1fb1c2a7d80e93f611
Authorization: Bearer <token>
```

`200` closes the session. A player that disappears without DELETE is
closed by WebRTC itself when its peer connection fails.

## Errors

| Status | When |
|---|---|
| 400 | the body is not a valid SDP offer |
| 401 | `token` is set and the request has no or a wrong `Authorization: Bearer` |
| 404 | unknown stream, or DELETE of an unknown session |
| 405 | `PATCH` (trickle ICE is not supported) or another method |
| 406 | the camera has no track WHEP can send, or the offer has none of them |
| 415 | `Content-Type` is not `application/sdp` |
| 503 | the camera is not reachable or sent no codecs within 10 s; `max_viewers` reached |

CORS is open (`Access-Control-Allow-Origin: *`), and `Location` is exposed,
so a page on another origin can play a stream.

## curl

The offer must come from a WebRTC stack, so curl alone cannot play a
stream, but it shows the errors:

```bash
curl -i -X POST -H 'Content-Type: application/sdp' --data-binary @offer.sdp \
     -H 'Authorization: Bearer secret' http://127.0.0.1:8083/whep/cam1
```

## JavaScript

```js
const pc = new RTCPeerConnection({ iceServers: [{ urls: 'stun:stun.l.google.com:19302' }] });
pc.addTransceiver('video', { direction: 'recvonly' });
pc.addTransceiver('audio', { direction: 'recvonly' });
pc.ontrack = (e) => { video.srcObject ??= new MediaStream(); video.srcObject.addTrack(e.track); };
await pc.setLocalDescription(await pc.createOffer());
await new Promise((ok) => { // non-trickle: wait for the candidates
  pc.onicegatheringstatechange = () => pc.iceGatheringState === 'complete' && ok();
  setTimeout(ok, 2000);
});
const res = await fetch('http://127.0.0.1:8083/whep/cam1', {
  method: 'POST',
  headers: { 'Content-Type': 'application/sdp' },
  body: pc.localDescription.sdp,
});
const session = new URL(res.headers.get('Location'), res.url);
await pc.setRemoteDescription({ type: 'answer', sdp: await res.text() });
// to stop: fetch(session, { method: 'DELETE' }); pc.close();
```

## GStreamer

`whepsrc` from gst-plugins-rs:

```bash
gst-launch-1.0 whepsrc whep-endpoint=http://127.0.0.1:8083/whep/cam1 ! ...
```
