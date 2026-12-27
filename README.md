<a id="russian"></a>

# sipcli

**Русский** | [English](#english)

Консольный SIP-софтфон для Linux на Go: звонки с микрофона, в режиме виртуальной звуковой карты
или трансляция интернет-радио в звонок.

Сообщения программы и справка `-help` выводятся на английском.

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
| `-local-ip` | выбирает ОС | локальный IPv4-адрес для SIP, RTP и STUN |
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
| `-msg-to`, `-msg` | выключены | отправить сообщение при запуске |
| `-exit` | `false` | выйти после `-msg` и/или `-call` |
| `-radio-reconn` | `false` | переподключать поток радио при обрыве |
| `-radio-timeout` | `10s` | с `-radio-reconn`: сколько ждать данных до перезапуска |
| `-expires` | `300` | срок регистрации в секундах, обновление на половине срока |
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

**Отправить сообщение и выйти**

```bash
./sipcli -server 192.168.1.10 -user 1001 -msg-to 1002 -msg "Сервер перезагружен" -exit
echo $?   # 0: доставлено или принято сервером, 1: нет
```

С `-call` и `-exit` программа выходит после завершения разговора (и всех повторов `-recall` / `-reconn`);
код 0, если разговор состоялся. С `-recall` без `-retry-max` повторы не кончаются.

**Переподключение радио**

```bash
./sipcli -server 192.168.1.10 -user 1001 -call 1002 -radio "http://example.com/stream.mp3" -radio-reconn -reconn
```

`-radio-reconn` восстанавливает поток внутри того же звонка (пауза `-retry-delay`), до восстановления идёт
тишина. `-reconn` отвечает за сам звонок. Конец потока тоже считается обрывом, поэтому обычный файл
будет проигрываться по кругу.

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
| `startup.go` | действия при запуске и выход |
| `radio.go` | переподключение радио |
| `message.go` | SIP MESSAGE |
| `main.go` | параметры, логика звонков, SDP |
| `sip.go` | разбор сообщений, Digest-авторизация |
| `net.go` | STUN, выбор RTP-порта |
| `media.go` | кодеки, RTP, jitter buffer, источники звука |
| `audio.go` | виртуальные устройства |

## Зависимости

[gotranspile/g722](https://github.com/gotranspile/g722): кодек G.722.

---

<a id="english"></a>

# sipcli (English)

[Русский](#russian) | **English**

A command-line SIP softphone for Linux written in Go: talk through your microphone, use it as a virtual
sound card, or stream internet radio into a call.

> **Status: prototype.** Calls have been tested between two sipcli instances on x86_64 with simulated audio.
> Asterisk registration, STUN, real audio devices and ARM have not been tested yet.

## Features

- SIP over UDP: registration (Digest MD5), incoming and outgoing calls
- G.722, G.711 A-law and µ-law codecs with configurable priority
- STUN and symmetric RTP for NAT traversal
- Configurable RTP port range
- Virtual devices **SIP_Speaker** and **SIP_Mic** (PulseAudio / PipeWire)
- Sending and receiving text messages (SIP MESSAGE)
- Internet radio into a call (via `ffmpeg`) and auto-answer
- CGO-free build: x86_64, aarch64, armv7l

## Requirements

| Purpose | What you need |
|---|---|
| Building | Go 1.22+ |
| Microphone, speakers, virtual sound card | `parec`, `pacat`, `pactl` and PulseAudio or PipeWire (`pipewire-pulse`) |
| `-radio` mode | `ffmpeg` |

```bash
# Debian / Ubuntu
sudo apt install pulseaudio-utils ffmpeg
```

## Building

```bash
git clone https://github.com/<your-username>/sipcli.git
cd sipcli
CGO_ENABLED=0 go build -o sipcli .
```

Cross-compilation:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o dist/sipcli-linux-x86_64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o dist/sipcli-linux-aarch64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o dist/sipcli-linux-armv7l .
```

## Quick start

```bash
export SIP_PASS='secret'
./sipcli -server 192.168.1.10 -user 1001
```

Console commands:

| Command | Action |
|---|---|
| `call 1002` | call a number (or `call sip:user@host`) |
| `answer` | answer |
| `hangup` | hang up or reject an incoming call |
| `msg 1002 text` | send a message (one line, up to 1000 bytes) |
| `quit` | unregister and exit |

## Options

| Flag | Default | Description |
|---|---|---|
| `-server` | required | SIP server `host[:port]` |
| `-user` | required | extension or login |
| `-auth-user` | = `-user` | authentication login |
| `-password` | `$SIP_PASS` | password (the environment variable is safer) |
| `-domain` | server host | SIP domain |
| `-local-ip` | chosen by OS | local IPv4 address for SIP, RTP and STUN |
| `-sip-port` | any | local SIP port |
| `-register` | `true` | register with the server |
| `-stun` | off | STUN server `host:port` |
| `-rtp-ports` | `10000-10100` | RTP port range (even ports are used) |
| `-codecs` | `g722,pcma,pcmu` | codecs in order of priority |
| `-virtual-device` | `false` | sound card mode |
| `-mic`, `-speaker` | system | PulseAudio devices |
| `-radio` | off | stream URL used instead of the microphone |
| `-call` | off | call a number right after start |
| `-recall` | `false` | redial if the call failed or was ended by anyone but you |
| `-reconn` | `false` | restore registration and the call after a connection loss |
| `-retry-delay` | `5s` | pause before a retry |
| `-retry-max` | `0` | maximum consecutive retries, 0 means unlimited |
| `-rtp-timeout` | `20s` | with `-reconn`: time without RTP before the call counts as lost |
| `-msg-to`, `-msg` | off | send a message at startup |
| `-exit` | `false` | exit after `-msg` and/or `-call` |
| `-radio-reconn` | `false` | reconnect the radio stream when it drops |
| `-radio-timeout` | `10s` | with `-radio-reconn`: time without data before a restart |
| `-expires` | `300` | registration lifetime in seconds, refreshed at half of it |
| `-auto-answer` | `false` | answer calls automatically |

## Examples

**Behind NAT**

```bash
./sipcli -server sip.example.com -user 1001 -stun stun.l.google.com:19302
```

**Virtual sound card**

```bash
./sipcli -server 192.168.1.10 -user 1001 -virtual-device
```

In the application you want, select the **SIP_Speaker** output and the **SIP_Mic** microphone. The devices are
removed on exit. After `kill -9` unload them manually: `pactl list short modules`, then `pactl unload-module <id>`.

**Call at startup**

```bash
./sipcli -server 192.168.1.10 -user 1001 -call 1002
./sipcli -server 192.168.1.10 -user 1001 -call 1002 -radio "http://example.com/stream.mp3"
```

The call starts after successful registration (immediately with `-register=false`). Only one attempt is made,
and the program keeps running after the call ends.

**Continuous broadcast with recovery**

```bash
./sipcli -server 192.168.1.10 -user 1001 -call 1002 -radio "http://example.com/stream.mp3" -recall -reconn
```

`-reconn` redials only after a connection loss (no RTP, no response, 408 and 5xx errors) and retries
registration. `-recall` also redials when the callee is busy, rejects the call or hangs up.
Both apply to outgoing calls only. The `hangup` command cancels retries.
If the other side puts you on hold or uses silence suppression and sends no RTP, increase `-rtp-timeout`.
A change of the server's own IP address requires a restart.

**Send a message and exit**

```bash
./sipcli -server 192.168.1.10 -user 1001 -msg-to 1002 -msg "Server rebooted" -exit
echo $?   # 0: delivered or accepted by the server, 1: not sent
```

With `-call` and `-exit` the program exits after the conversation ends (including all `-recall` / `-reconn`
retries); the exit code is 0 if the conversation took place. With `-recall` and no `-retry-max` retries never end.

**Radio reconnection**

```bash
./sipcli -server 192.168.1.10 -user 1001 -call 1002 -radio "http://example.com/stream.mp3" -radio-reconn -reconn
```

`-radio-reconn` restores the stream within the same call (pause set by `-retry-delay`); silence is sent until
then. `-reconn` takes care of the call itself. The end of a stream also counts as a drop, so a regular file
will play in a loop.

**Radio auto-answer**

```bash
./sipcli -server 192.168.1.10 -user 1001 -auto-answer -radio "http://example.com/stream.mp3"
```

A direct stream link is required. No sound card is needed, and the caller's voice is not played.

## Asterisk setup (chan_pjsip)

Part of the endpoint section:

```ini
allow=!all,g722,alaw,ulaw
direct_media=no
rtp_symmetric=yes
force_rport=yes
rewrite_contact=yes
```

For messages between users, add `message_context=messages` to the endpoint, and this to `extensions.conf`:

```ini
[messages]
exten => _X.,1,MessageSend(pjsip:${EXTEN},${MESSAGE(from)})
 same => n,Hangup()
```

## Security

- TLS and SRTP are not supported: signalling and voice are sent unencrypted. Use a trusted network or a VPN.
- SIP messages are accepted only from the `-server` IP address. This does not protect against source spoofing.
- `-auto-answer` without `-radio` opens your microphone to anyone who gets through. Restrict calls in the dialplan.

## Limitations

UDP and IPv4 only, one call at a time. No TURN, DTMF, call hold or transfer, PRACK or echo cancellation.
The jitter buffer is basic. There is no Windows version.

## Project layout

| File | Contents |
|---|---|
| `reconnect.go` | redialling and connection recovery |
| `startup.go` | startup actions and exit |
| `radio.go` | radio reconnection |
| `message.go` | SIP MESSAGE |
| `main.go` | options, call logic, SDP |
| `sip.go` | message parsing, Digest authentication |
| `net.go` | STUN, RTP port selection |
| `media.go` | codecs, RTP, jitter buffer, audio sources |
| `audio.go` | virtual devices |

## Dependencies

[gotranspile/g722](https://github.com/gotranspile/g722): G.722 codec.
