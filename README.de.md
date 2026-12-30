[English](README.md) · [Русский](README.ru.md) · [简体中文](README.zh-CN.md) · [Español](README.es.md) · [Português (Brasil)](README.pt-BR.md) · **Deutsch** · [Français](README.fr.md)

# RTSPtoWHEP

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Anleitung](doc/guide.md) · [API](doc/api.md) · [Konfiguration](config.json) · [Compose](doc/compose.yaml) · [Aus Quellcode bauen](go.mod)

**Medienfluss** · RTSP → WHEP · H.264 · G.711 / Opus

Senden Sie ein SDP-Angebot an WHEP. Beenden Sie die Sitzung über die zurückgegebene Location.

<p align="center">
  <img src="doc/img/desktop-player.jpg" alt="Player in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-player.jpg" alt="Player on a phone" width="22%">
</p>

## Lokaler Start · Go 1.26.0+

Verwenden Sie eine eigene Testquelle. Speichern Sie Zugangsdaten außerhalb des Repositorys. Starten Sie jeweils nur einen Server. Ersetzen Sie die Beispieladresse vor der Freigabe durch Ihre eigene Quelle.

```sh
git clone https://github.com/deepch/RTSPtoWHEP.git
cd RTSPtoWHEP
go run . -config config.json
```

### Konfiguration · [config.json](config.json)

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
      "url": "rtsp://127.0.0.1:8554/demo",
      "on_demand": true,
      "disable_audio": false
    }
  }
}
```

[MediaMTX](https://github.com/bluenviron/mediamtx) + FFmpeg · localhost

```sh
ffmpeg -re -f lavfi -i testsrc2=size=640x360:rate=25 -c:v libx264 -bf 0 -g 25 -f rtsp -rtsp_transport tcp rtsp://127.0.0.1:8554/demo
```

Öffnen Sie die unten angegebene Seite. Prüfen Sie bei fehlendem Bild das erste Schlüsselbild, die Codec-Unterstützung und die Firewall.

<http://127.0.0.1:8083/stream/player/cam1> · [API](doc/api.md) `POST /whep/cam1`

Verwenden Sie H.264 mit kurzen Schlüsselbildabständen. Prüfen Sie bei WebRTC auch dann ICE, wenn HTTP funktioniert.

### Docker Compose · Linux

Bauen Sie das Image lokal. Das Compose-Beispiel nutzt unter Linux das Hostnetzwerk. Verwenden Sie ein privates Netz.

```sh
docker compose -f doc/compose.yaml up --build
```

Im Container verweist die Loopback-Adresse auf den Container selbst. Für eine Quelle auf dem Host tragen Sie eine erreichbare Adresse in eine private Konfigurationskopie ein.

Setzen Sie im Bridge-Modus diese Felder unter server und tragen Sie eine erreichbare Hostadresse in ice_candidates ein. `webrtc_port_min=50000, webrtc_port_max=50100`.

```sh
docker build -t rtsptowhep:local .
docker run --rm -p 8083:8083 -p 50000-50100:50000-50100/udp -v "$PWD/config.json:/app/config.json:ro" rtsptowhep:local
```

### Entwicklung

```sh
go test -short ./...
python3 .github/check_docs.py
```

Verwandte Projekte · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
