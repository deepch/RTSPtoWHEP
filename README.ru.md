[English](README.md) · **Русский**

# RTSPtoWHEP

Отдаёт RTSP-камеры по WHEP. Один бинарный файл на Go, без ffmpeg, без
GStreamer и без перекодирования: H.264 и G.711/Opus идут с камеры в плеер
как есть.

[WHEP](https://datatracker.ietf.org/doc/draft-ietf-wish-whep/) — это
воспроизведение WebRTC по обычному HTTP: плеер отправляет POST с SDP offer и
получает в ответ SDP answer. Подходит любой WHEP-плеер: страница, встроенная
в сервер, GStreamer `whepsrc` или несколько строк JavaScript.

> Полный веб-интерфейс — в [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC);
> HLS, MSE и REST API — в [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb).

## Быстрый старт

Нужен Go 1.25 или новее.

```bash
git clone https://github.com/deepch/RTSPtoWHEP
cd RTSPtoWHEP
# впишите адрес камеры в config.json
go run .
```

Откройте <http://127.0.0.1:8083>, чтобы смотреть все камеры в браузере.
Каждая камера — это WHEP-адрес:

```
http://127.0.0.1:8083/whep/cam1
```

Вставьте этот адрес в любой WHEP-плеер. Если задан `token`, плеер передаёт
его в заголовке `Authorization: Bearer <token>`.

Сборка и Docker:

```bash
CGO_ENABLED=0 go build -o rtsptowhep .
./rtsptowhep -config /etc/rtsptowhep.json

docker build -t rtsptowhep .
docker run --network host -v $PWD/config.json:/app/config.json rtsptowhep
```

## Как добавить камеру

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

Ключ в `streams` — это имя в адресе: `cam1` играет по `/whep/cam1`. После
правки файла перезапустите сервер.

| Ключ | Значение |
|---|---|
| `http_port` | адрес для прослушивания, `:8083` или `127.0.0.1:8083` |
| `token` | Bearer-токен для WHEP-адресов; пусто — без авторизации |
| `ice_servers` | дополнительные STUN/TURN. `stun:stun.l.google.com:19302` используется всегда, если `no_default_stun` не `true` |
| `ice_username`, `ice_credential` | логин и пароль TURN |
| `ice_candidates` | публичные IP для анонса (Docker bridge, облачная VM, NAT 1:1) |
| `webrtc_port_min`, `webrtc_port_max` | диапазон UDP-портов для медиа, оба или ни одного |
| `url` | `rtsp://` или `rtsps://`; спецсимволы в пароле кодируйте (`@` → `%40`) |
| `on_demand` | подключаться к камере, только пока кто-то смотрит |
| `disable_audio` | не запрашивать звук |
| `max_viewers` | зрителей одновременно, 0 — без ограничения |
| `udp` | просить у камеры RTP по UDP вместо TCP |
| `insecure_tls` | `rtsps://`: принимать самоподписанный сертификат |
| `debug` | писать в лог RTSP-диалог |

С неизвестным ключом сервер не запускается, поэтому опечатка не пройдёт
незамеченной.

## WHEP API

| Запрос | Ответ |
|---|---|
| `POST /whep/{name}`, `Content-Type: application/sdp`, тело — SDP offer | `201 Created`, SDP answer, `Location: /whep/{name}/{session}` |
| `DELETE /whep/{name}/{session}` | `200`, сессия закрыта |
| `PATCH` | `405`: trickle ICE не поддерживается, отправляйте offer вместе с кандидатами |
| `GET /` | страница плеера со всеми камерами; `/?stream=cam1` — одна камера |
| `GET /streams` | имена потоков в JSON |

Ошибки: 401 — неверный токен, 404 — нет такого потока, 406 — нет
воспроизводимой дорожки (только AAC, H.265), 415 — тело не
`application/sdp`, 503 — камера недоступна. Подробнее, с примерами для curl
и JavaScript: [doc/api.md](doc/api.md).

## Как это работает

```
камера ──RTSP──▶ relay (одна сессия на камеру, кэш GOP) ──▶ WHEP-сессия ──WebRTC──▶ плеер
```

Сервер читает камеры через vdk
[`format/rtsp`](https://github.com/deepch/vdk/tree/master/format/rtsp)
и [`av/relay`](https://github.com/deepch/vdk/tree/master/av/relay), а
зрителей обслуживает через
[`format/whep`](https://github.com/deepch/vdk/tree/master/format/whep).
Новый зритель постоянно подключённой камеры начинает с закэшированного
ключевого кадра, поэтому картинка появляется сразу.

## Ограничения

- **Кодеки.** Видео: H.264. Звук: PCMA, PCMU (G.711, 8 кГц), Opus. AAC и
  H.265 пропускаются; камера с H.264 + AAC играет без звука.
- **ICE без trickle.** Answer содержит кандидатов сервера, offer должен
  содержать кандидатов плеера. Все WHEP-плееры так и делают.
- **Сеть.** WebRTC нужен UDP-путь от плеера до сервера. Через интернет или
  в Docker задайте `webrtc_port_min`/`webrtc_port_max`, пробросьте или
  опубликуйте эти порты и впишите публичный IP в `ice_candidates`, либо
  добавьте TURN-сервер.

## Разработка

```bash
go test -race ./...
```

Тест прогоняет настоящий WebRTC-клиент pion через WHEP-адрес.

## Лицензия

MIT.
