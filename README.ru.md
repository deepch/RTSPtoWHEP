[English](README.md) · **Русский** · [简体中文](README.zh-CN.md) · [Español](README.es.md) · [Português (Brasil)](README.pt-BR.md) · [Deutsch](README.de.md) · [Français](README.fr.md)

# RTSPtoWHEP

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Руководство](doc/guide.md) · [API](doc/api.md) · [Конфигурация](config.json) · [Compose](doc/compose.yaml) · [Сборка из исходников](go.mod)

**Путь медиаданных** · RTSP → WHEP · H.264 · G.711 / Opus

Отправьте предложение SDP на адрес WHEP. Для завершения сеанса используйте полученный Location.

Смотрите RTSP-камеры по WHEP. Один небольшой бинарный файл на Go, без
ffmpeg, без GStreamer и без перекодирования: H.264 с камеры уходит в плеер
как есть, с задержкой меньше секунды.

[WHEP](https://datatracker.ietf.org/doc/draft-ietf-wish-whep/) — это
воспроизведение WebRTC по обычному HTTP: плеер отправляет POST с SDP offer и
получает в ответ SDP answer, без websocket и без своей сигнализации. Каждая
камера — это WHEP-адрес, который открывает любой WHEP-плеер, а встроенный
веб-интерфейс показывает камеры в браузере.

> WebRTC-плеер со своей сигнализацией — в
> [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC); HLS, MSE и REST API —
> в [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb).

<p align="center">
  <img src="doc/img/desktop-player.jpg" alt="Плеер в браузере на компьютере" width="74%">
  &nbsp;
  <img src="doc/img/mobile-player.jpg" alt="Плеер на телефоне" width="22%">
</p>

- **Стандартный WHEP.** `POST /whep/{name}` с `application/sdp`, ответ `201
  Created` с answer и `Location`, `DELETE` — завершить. Bearer-токен, если
  задан.
- **Мгновенный старт.** Постоянно подключённые камеры хранят последний GOP,
  поэтому новый зритель видит картинку за доли секунды.
- Видео **H.264**, звук **G.711 и Opus** — без перекодирования. RTSP по
  TCP, UDP или TLS.
- **Сетка, встраивание, телефон.** Все камеры на одной странице, «голый»
  плеер для iframe, вёрстка для телефона.
- **Компактно.** Один статический бинарник с интерфейсом внутри, без cgo и
  без ffmpeg.

| Руководство | Архитектура | API |
|---|---|---|
| [установка, сеть, плееры, неполадки](doc/guide.md) | [поток данных, жизнь сессии, таймауты](doc/architecture.md) | [WHEP-адрес с примерами](doc/api.md) |

## Быстрый старт

Нужен Go 1.26 или новее.

```bash
git clone https://github.com/deepch/RTSPtoWHEP
cd RTSPtoWHEP
# впишите адрес камеры в config.json
go run .
```

Откройте <http://127.0.0.1:8083>, чтобы смотреть в браузере, или передайте
WHEP-плееру адрес камеры:

```
http://127.0.0.1:8083/whep/cam1
```

Веб-интерфейс встроен в бинарный файл, поэтому собранный бинарник
запускается из любого каталога:

```bash
CGO_ENABLED=0 go build -o rtsptowhep .
./rtsptowhep -config /etc/rtsptowhep.json
```

Docker:

```bash
docker build -t rtsptowhep .
docker run --network host -v $PWD/config.json:/app/config.json rtsptowhep
```

Медиа WebRTC идёт через UDP-порты, выбираемые во время работы, поэтому в
Docker используйте `--network host` или зафиксируйте диапазон через
`webrtc_port_min`/`webrtc_port_max`, опубликуйте его
(`-p 50000-50100:50000-50100/udp`) и укажите IP хоста в `ice_candidates`.

<p align="center">
  <img src="doc/img/desktop-grid.jpg" alt="Все камеры на одной странице" width="74%">
</p>

## Как это работает

```mermaid
flowchart LR
    cam["камера"] -- "RTSP" --> relay["av/relay<br/>одна сессия на камеру"]
    relay --> gop[("кэш GOP")]
    gop --> s1["WHEP-сессия"] -- "SRTP" --> p1["браузер"]
    gop --> s2["WHEP-сессия"] -- "SRTP" --> p2["WHEP-плеер"]
```

1. Плеер отправляет SDP offer на `POST /whep/{name}`. Это запускает поток
   по требованию и ждёт его кодеки (для H.264 — пока не станут известны SPS
   и PPS).
2. Сервер отвечает `201 Created` с SDP answer и `Location`. Когда пир
   подключился, сервер подписывает зрителя на поток и начинает копировать
   пакеты в WebRTC-пир.
3. Зритель постоянного потока начинает с последнего ключевого кадра (поток
   хранит последний GOP), поэтому картинка появляется сразу; поток по
   требованию начинает со следующего ключевого кадра. Отставший зритель
   теряет пакеты и продолжает со следующего ключевого кадра, поэтому он
   никогда не показывает битую картинку и не тормозит других зрителей.
4. `DELETE` на `Location` или ушедший пир закрывает сессию и освобождает
   зрителя. Поток по требованию отключается от камеры, если 20 с у него не
   было зрителей; постоянный поток переподключается бесконечно.

Схемы последовательности и жизненного цикла — в
[doc/architecture.md](doc/architecture.md).

Код — три пакета проекта и один пакет vdk:

| Пакет | Задача |
|---|---|
| `internal/config` | `config.json`: разбор, значения по умолчанию, проверка |
| `internal/server` | страницы, WHEP-адрес, `max_viewers`, поток → WHEP-зритель |
| `internal/whep` | WHEP-сессии: offer/answer, `Location`, `DELETE`, токен, WebRTC-пиры |
| vdk `av/relay` | RTSP-сессии (vdk `format/rtsp`), переподключения, раздача зрителям |

`main.go` связывает их вместе и обрабатывает флаги и завершение работы.

## Настройка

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
      "url": "rtsp://127.0.0.1:554/Streaming/Channels/101",
      "on_demand": true,
      "disable_audio": false
    }
  }
}
```

Ключ в `streams` — это имя в адресе: `cam1` играет по `/whep/cam1` и
`/stream/player/cam1`.

| Ключ | Значение |
|---|---|
| `http_port` | адрес для прослушивания, `:8083` или `127.0.0.1:8083` |
| `token` | Bearer-токен для `/whep/`; пусто — без авторизации. Откройте веб-интерфейс один раз с `?token=...`, и браузер его запомнит |
| `ice_servers` | URL STUN/TURN. Их использует сервер **и** они передаются веб-плееру. `stun:stun.l.google.com:19302` добавляется всегда |
| `ice_username`, `ice_credential` | учётные данные TURN |
| `no_default_stun` | `true` убирает STUN-сервер Google, например в локальной сети без интернета |
| `ice_candidates` | публичные IP для анонса (Docker bridge, облачная ВМ, NAT 1:1) |
| `webrtc_port_min`, `webrtc_port_max` | диапазон UDP-портов для медиа; оба или ни одного, min < max |
| `url` | URL `rtsp://` или `rtsps://`. Спецсимволы в пароле кодируйте процентами (`@` → `%40`) |
| `on_demand` | подключаться к камере, только пока кто-то смотрит |
| `disable_audio` | не настраивать аудиодорожку |
| `max_viewers` | зрителей одновременно, 0 — без ограничения; остальные получают 503 |
| `udp` | просить у камеры RTP по UDP вместо TCP |
| `insecure_tls` | `rtsps://`: принимать самоподписанный сертификат камеры |
| `debug` | писать в лог диалог RTSP |

О неизвестных ключах сообщается при запуске. Без файла конфигурации сервер
запускается с флагами: `-listen :8083 -udp_min 50000 -udp_max 50100
-ice_server stun:... -token secret`. `-config path` выбирает файл.

## HTTP API

| Запрос | Ответ |
|---|---|
| `POST /whep/{name}`, `Content-Type: application/sdp` | `201 Created`, SDP answer, `Location: /whep/{name}/{session}` |
| `DELETE /whep/{name}/{session}` | `200`, сессия закрыта |
| `PATCH /whep/...` | `405`: trickle ICE не поддерживается, отправляйте offer вместе с кандидатами |
| `GET /` | перенаправление на плеер первого потока |
| `GET /stream/player/{name}` | страница плеера; `?embed=1` — «голый» плеер для `<iframe>` |
| `GET /grid` | все камеры на одной странице; `?streams=a,b` — выбранные |

Ошибки: 401 — неверный токен, 404 — нет такого потока, 406 — нет
воспроизводимой дорожки, 415 — тело не `application/sdp`, 503 — камера
недоступна или достигнут `max_viewers`. Подробности и примеры для curl и
JavaScript: [doc/api.md](doc/api.md).

## Ограничения

- **Кодеки.** Видео: H.264. Звук: PCMA (G.711 A-law), PCMU (G.711 µ-law),
  Opus. AAC и H.265 пропускаются: камера с H.264 + AAC играет без звука, а
  её звук в answer помечен inactive, чтобы плеер его не ждал. Переключите
  камеру на H.264 и G.711.
- **Профиль H.264.** Браузеры декодируют только 4:2:0; кодируйте без
  B-кадров (`-profile:v baseline -bf 0 -pix_fmt yuv420p` в ffmpeg).
- **ICE без trickle.** Answer содержит кандидатов сервера, собранных за
  2 с; offer должен содержать кандидатов плеера. WHEP-плееры и встроенный
  интерфейс так и делают.
- **Сеть.** WebRTC нужен UDP-путь между плеером и сервером. Через интернет,
  за NAT или в Docker нужен STUN, часто TURN, или проброшенный диапазон
  портов и публичный IP в `ice_candidates`.
- **Учётные данные TURN** из `ice_servers` передаются веб-плееру, как в
  RTSPtoWebRTC; токен защищает только `/whep/`.

## Разработка

```bash
go test -race ./...
```

Тесты прогоняют настоящий WebRTC-клиент pion через WHEP-адрес: offer,
answer, пакеты H.264 и G.711, `DELETE`, токен, `max_viewers`, AAC.

## Лицензия

MIT. Авторы: [deepch](https://github.com/deepch) (стриминг),
[vdalex25](https://github.com/vdalex25) (веб-интерфейс из RTSPtoWebRTC).

## Локальный запуск · Go 1.26.0+

Используйте свой тестовый источник. Храните пароли вне рабочей копии. Запускайте по одному серверу. Перед совместным использованием замените пример адресом своего источника.

```sh
git clone https://github.com/deepch/RTSPtoWHEP.git
cd RTSPtoWHEP
go run . -config config.json
```

### Конфигурация · [config.json](config.json)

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

Откройте страницу ниже. Если нет изображения, проверьте первый ключевой кадр, поддержку кодека и правила брандмауэра.

<http://127.0.0.1:8083/stream/player/cam1> · [API](doc/api.md) `POST /whep/cam1`

Выберите H.264 с коротким интервалом ключевых кадров. Для WebRTC проверьте ICE, даже если HTTP работает.

### Docker Compose · Linux

Соберите образ локально. Пример Compose использует сеть хоста в Linux. Работайте в частной сети.

```sh
docker compose -f doc/compose.yaml up --build
```

В контейнере локальный адрес ведёт в сам контейнер. Для источника на хосте укажите доступный адрес в отдельной копии конфигурации.

Для сети bridge задайте эти поля в server и укажите доступный адрес хоста в ice_candidates. `webrtc_port_min=50000, webrtc_port_max=50100`.

```sh
docker build -t rtsptowhep:local .
docker run --rm -p 8083:8083 -p 50000-50100:50000-50100/udp -v "$PWD/config.json:/app/config.json:ro" rtsptowhep:local
```

### Разработка

```sh
go test -short ./...
python3 .github/check_docs.py
```

Связанные проекты · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
