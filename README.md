# sipcli

Консольный SIP-софтфон для Linux на Go: звонки с микрофона, в режиме виртуальной звуковой карты
или трансляция интернет-радио в звонок.

> **Статус: прототип.** Звонки проверены между двумя экземплярами sipcli на x86_64 с имитацией звука.
> Регистрация на Asterisk, STUN, реальные аудиоустройства и ARM пока не проверялись.

## Возможности

- SIP по UDP: регистрация (Digest MD5), входящие и исходящие звонки
- Кодеки G.722, G.711 A-law и µ-law с настраиваемым приоритетом
- STUN и symmetric RTP для работы за NAT
- Выбор диапазона RTP-портов
- Виртуальные устройства **SIP_Speaker** и **SIP_Mic** (PulseAudio / PipeWire)
- Отправка и приём текстовых сообщений (SIP MESSAGE)
- Интернет-радио в звонок (через `ffmpeg`) и автоответ
- Сборка без CGO: x86_64, aarch64, armv7l

## Требования

| Для чего | Что нужно |
|---|---|
| Сборка | Go 1.22+ |
| Микрофон, динамики, виртуальная карта | `parec`, `pacat`, `pactl` и PulseAudio или PipeWire (`pipewire-pulse`) |
| Режим `-radio` | `ffmpeg` |

```bash
# Debian / Ubuntu
sudo apt install pulseaudio-utils ffmpeg
```

## Сборка

```bash
git clone https://github.com/<ваш-логин>/sipcli.git
cd sipcli
CGO_ENABLED=0 go build -o sipcli .
```

Кросс-компиляция:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o dist/sipcli-linux-x86_64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o dist/sipcli-linux-aarch64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o dist/sipcli-linux-armv7l .
```

## Быстрый старт

```bash
export SIP_PASS='secret'
./sipcli -server 192.168.1.10 -user 1001
```

Команды в консоли:

| Команда | Действие |
|---|---|
| `call 1002` | позвонить на номер (или `call sip:user@host`) |
| `answer` | ответить |
| `hangup` | отбой или отклонить входящий |
| `msg 1002 текст` | отправить сообщение (одна строка, до 1000 байт) |
| `quit` | снять регистрацию и выйти |

## Параметры

| Ключ | По умолчанию | Описание |
|---|---|---|
| `-server` | обязательный | SIP-сервер `host[:port]` |
| `-user` | обязательный | номер или логин |
| `-auth-user` | = `-user` | логин для авторизации |
| `-password` | `$SIP_PASS` | пароль (переменная окружения безопаснее) |
| `-domain` | хост сервера | SIP-домен |
| `-sip-port` | любой | локальный SIP-порт |
| `-register` | `true` | регистрироваться на сервере |
| `-stun` | выключен | STUN-сервер `host:port` |
| `-rtp-ports` | `10000-10100` | диапазон RTP-портов (используются чётные) |
| `-codecs` | `g722,pcma,pcmu` | кодеки по приоритету |
| `-virtual-device` | `false` | режим звуковой карты |
| `-mic`, `-speaker` | системные | устройства PulseAudio |
| `-radio` | выключен | URL потока вместо микрофона |
| `-call` | выключен | позвонить на номер сразу после запуска |
| `-recall` | `false` | перезванивать, если звонок не состоялся или прерван не вами |
| `-reconn` | `false` | восстанавливать регистрацию и звонок после потери связи |
| `-retry-delay` | `5s` | пауза перед повтором |
| `-retry-max` | `0` | максимум повторов подряд, 0 без ограничения |
| `-rtp-timeout` | `20s` | с `-reconn`: сколько ждать RTP до признания обрыва |
| `-auto-answer` | `false` | отвечать на звонки автоматически |

## Примеры

**За NAT**

```bash
./sipcli -server sip.example.com -user 1001 -stun stun.l.google.com:19302
```

**Виртуальная звуковая карта**

```bash
./sipcli -server 192.168.1.10 -user 1001 -virtual-device
```

В нужном приложении выберите выход **SIP_Speaker** и микрофон **SIP_Mic**. Устройства удаляются при выходе.
После `kill -9` их нужно выгрузить вручную: `pactl list short modules`, затем `pactl unload-module <id>`.

**Дозвон при запуске**

```bash
./sipcli -server 192.168.1.10 -user 1001 -call 1002
./sipcli -server 192.168.1.10 -user 1001 -call 1002 -radio "http://example.com/stream.mp3"
```

Звонок начинается после успешной регистрации (с `-register=false` сразу). Делается одна попытка,
после отбоя программа продолжает работать.

**Постоянная трансляция с восстановлением**

```bash
./sipcli -server 192.168.1.10 -user 1001 -call 1002 -radio "http://example.com/stream.mp3" -recall -reconn
```

`-reconn` перезванивает только после обрыва связи (нет RTP, нет ответа, ошибки 408 и 5xx) и повторяет
регистрацию. `-recall` перезванивает и тогда, когда абонент занят, отклонил вызов или положил трубку.
Оба действуют только на исходящие звонки. Команда `hangup` отменяет повторы.
Если собеседник на удержании или подавляет тишину и не шлёт RTP, увеличьте `-rtp-timeout`.
Смена IP самого сервера требует перезапуска.

**Радио-автоответчик**

```bash
./sipcli -server 192.168.1.10 -user 1001 -auto-answer -radio "http://example.com/stream.mp3"
```

Нужна прямая ссылка на поток. Звуковая карта не требуется, голос собеседника не воспроизводится.

## Настройка Asterisk (chan_pjsip)

Фрагмент секции endpoint:

```ini
allow=!all,g722,alaw,ulaw
direct_media=no
rtp_symmetric=yes
force_rport=yes
rewrite_contact=yes
```

Для сообщений между абонентами добавьте в endpoint `message_context=messages`, а в `extensions.conf`:

```ini
[messages]
exten => _X.,1,MessageSend(pjsip:${EXTEN},${MESSAGE(from)})
 same => n,Hangup()
```

## Безопасность

- TLS и SRTP не поддерживаются: сигнализация и голос передаются открыто. Используйте доверенную сеть или VPN.
- SIP-сообщения принимаются только с IP-адреса из `-server`. Это не защищает от подмены адреса отправителя.
- `-auto-answer` без `-radio` включает микрофон любому, кто дозвонится. Ограничьте вызовы в диалплане.

## Ограничения

Только UDP и IPv4, один звонок одновременно. Нет TURN, DTMF, удержания и перевода вызова, PRACK,
эхоподавления. Jitter buffer простой. Версий для Windows нет.

## Структура проекта

| Файл | Содержимое |
|---|---|
| `reconnect.go` | автодозвон и восстановление связи |
| `message.go` | SIP MESSAGE |
| `main.go` | параметры, логика звонков, SDP |
| `sip.go` | разбор сообщений, Digest-авторизация |
| `net.go` | STUN, выбор RTP-порта |
| `media.go` | кодеки, RTP, jitter buffer, источники звука |
| `audio.go` | виртуальные устройства |

## Зависимости

[gotranspile/g722](https://github.com/gotranspile/g722): кодек G.722.
