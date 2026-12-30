[English](README.md) · [Русский](README.ru.md) · **简体中文** · [Español](README.es.md) · [Português (Brasil)](README.pt-BR.md) · [Deutsch](README.de.md) · [Français](README.fr.md)

# RTSPtoWHEP

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[指南](doc/guide.md) · [API](doc/api.md) · [配置](config.json) · [Compose](doc/compose.yaml) · [源码构建](go.mod)

**媒体路径** · RTSP → WHEP · H.264 · G.711 / Opus

向 WHEP 端点发送 SDP 提议，使用响应中的 Location 关闭会话。

<p align="center">
  <img src="doc/img/desktop-player.jpg" alt="Player in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-player.jpg" alt="Player on a phone" width="22%">
</p>

## 本地运行 · Go 1.26.0+

请使用自己的测试源。将凭据保存在仓库之外，每次只启动一个服务器。 共享服务前请改用自己的媒体源地址。

```sh
git clone https://github.com/deepch/RTSPtoWHEP.git
cd RTSPtoWHEP
go run . -config config.json
```

### 配置 · [config.json](config.json)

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

打开下方页面。若没有画面，请检查首个关键帧、编解码器支持和防火墙规则。

<http://127.0.0.1:8083/stream/player/cam1> · [API](doc/api.md) `POST /whep/cam1`

使用关键帧间隔较短的 H.264。使用 WebRTC 时，即使 HTTP 正常也要检查 ICE 连接。

### Docker Compose · Linux

在本地构建镜像。Compose 示例使用 Linux 主机网络，请在私有网络中运行。

```sh
docker compose -f doc/compose.yaml up --build
```

容器中的回环地址指向容器自身。若媒体源在宿主机，请在私有配置副本中使用可达的地址。

使用桥接网络时，在 server 下设置以下字段，并在 ice_candidates 中填写可达的宿主机地址。 `webrtc_port_min=50000, webrtc_port_max=50100`.

```sh
docker build -t rtsptowhep:local .
docker run --rm -p 8083:8083 -p 50000-50100:50000-50100/udp -v "$PWD/config.json:/app/config.json:ro" rtsptowhep:local
```

### 开发

```sh
go test -short ./...
python3 .github/check_docs.py
```

相关项目 · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
