# xrayGOUI

*Read this in other languages: [English](README.md)*

Портативный веб-интерфейс для настройки и запуска [Xray](https://xtls.github.io/en/) в качестве клиентского прокси.

- **Бэкенд**: Go (только стандартная библиотека + `golang.org/x/sys` для реестра Windows).
- **Фронтенд**: обычные HTML/CSS/JS в папке `web\` — лежат в открытом виде, редактируются на лету без пересборки.
- **Portable**: все данные хранятся в папке `data\` рядом с исполняемым файлом. Ничего не пишется в `%APPDATA%`.
- **Mixed-порт**: Xray запускается с socks-inbound, который принимает и HTTP-, и SOCKS-прокси на одном порту (по умолчанию `127.0.0.1:10808`).
- **Маршрутизация**: кнопка 🔀 в шапке открывает окно «Маршрутизация» — правила разделения трафика общие для всех профилей: блокировать, пускать напрямую или через прокси-сервер, по фильтрам: домены, точные домены, теги `geosite.dat` / `geoip.dat`, IP/CIDR, порты, протоколы и сеть. Стратегия разрешения домена — `AsIs` / `IPIfNonMatch` / `IPOnDemand`. По умолчанию добавлены два встроенных правила-пресета (отмечены бейджем «пресет»): приватные IP-адреса и торрент-трафик (BitTorrent) — напрямую; их можно изменить, отключить или удалить как обычные правила. При сохранении правил конфигурации всех профилей перегенерируются, а запущенный Xray перезапускается.
- **Версионирование**: семантические версии `MAJOR.MINOR.PATCH`; версия отображается в шапке интерфейса, доступна через `xraygoui.exe -version` и `GET /api/status`. Правила — в [VERSIONING.md](VERSIONING.md).

## Требуется отдельно скачать Xray

Программа **не** включает в себя ядро Xray. Перед запуском его нужно отдельно
скачать из официального репозитория: <https://github.com/XTLS/Xray-core>
(бинарные файлы — на странице
[релизов](https://github.com/XTLS/Xray-core/releases)).

Возьмите архив для вашей платформы (для Windows — `Xray-windows-64.zip`) и
поместите его содержимое в папку `Xray\` рядом с `xraygoui.exe`, чтобы там
оказались хотя бы следующие файлы:

```
Xray\
├── xray.exe        — бинарный файл Xray (обязательно)
├── geoip.dat       — рекомендуется (для правил маршрутизации с geoip)
└── geosite.dat     — рекомендуется (для правил маршрутизации с geosite)
```

Если `Xray\xray.exe` отсутствует, приложение не запустится и сообщит:
`Xray не найден`. Папка `Xray\` исключена из git (см. `.gitignore`), поэтому
её нужно заполнить вручную.

## Структура

```
xrayGOUI\
├── xraygoui.exe        — GUI (веб-сервер)
├── Xray\               — бинарник Xray + geoip.dat / geosite.dat
├── web\                — фронтенд (index.html, app.js, style.css)
├── data\               — данные приложения (создаётся автоматически)
│   ├── settings.json   — общие настройки (mixed-порт, DNS, авторизация)
│   └── profiles\<имя>\ — профили: profile.json, config.json, access.log, error.log
├── stop.cmd / stop.ps1 — скрипты остановки Xray и xrayGOUI
├── cmd\xraygoui\       — точка входа
├── cmd\distbuild\      — сборщик portable-дистрибутива
└── internal\
    ├── config\         — хранилище + генерация конфигурации Xray
    ├── runner\         — запуск/остановка процесса Xray
    ├── proxy\          — системный прокси ОС (Windows: реестр HKCU)
    ├── tester\         — проверка соединения (DNS, TCP, TLS, прокси)
    └── server\         — HTTP-сервер и REST API
```

## Запуск

```
xraygoui.exe                 — запустить и открыть браузер
xraygoui.exe -no-browser     — без автооткрытия браузера
xraygoui.exe -port 9000      — изменить порт веб-интерфейса
xraygoui.exe -root <папка>   — корень приложения (по умолчанию — папка .exe)
xraygoui.exe -data-dir <папка> — папка данных (по умолчанию <root>\data)
```

Веб-интерфейс: http://127.0.0.1:8899

## Остановка

Запустите `stop.cmd` (или `stop.ps1`) в корне проекта — скрипт сначала корректно
останавливает Xray (через API веб-интерфейса, при неудаче — принудительно),
затем завершает xrayGOUI.

## Сборка из исходников

```
go build -o xraygoui.exe ./cmd/xraygoui
```

Примечание: папка `Xray\` не входит в git-репозиторий, поэтому скачайте
[Xray-core](https://github.com/XTLS/Xray-core) вручную (см. выше) — это нужно
и для запуска, и для `distbuild`, который копирует `Xray\` в дистрибутив.

## Portable-дистрибутив

Чтобы собрать готовый к переносу дистрибутив (исполняемый файл + веб-интерфейс + Xray + скрипты остановки):

```
go run ./cmd/distbuild
```

Результат собирается в `dist\xraygoui\` и упаковывается в `dist\xraygoui-dist.zip`:

```
dist\xraygoui\
├── xraygoui.exe
├── web\                — веб-интерфейс
├── Xray\               — бинарник Xray, geoip.dat / geosite.dat, wintun.dll
├── data\               — пустая; профили и настройки появятся при первом запуске
└── stop.cmd / stop.ps1
```

Папка полностью самодостаточна: скопируйте её (или распакуйте zip) на любой
компьютер с Windows и запустите `xraygoui.exe` — Go и исходный код не нужны.

Флаги:

```
go run ./cmd/distbuild -dist <папка> — папка вывода (по умолчанию dist)
go run ./cmd/distbuild -skip-zip     — не создавать zip-архив
```

Папка `dist\` исключена из git.

## REST API (кратко)

| Метод | Путь | Назначение |
|---|---|---|
| GET | `/api/status` | состояние Xray, mixed-порт, системный прокси |
| GET/PUT | `/api/settings` | общие настройки |
| GET/POST | `/api/profiles` | список / создание профилей |
| GET/PUT/DELETE | `/api/profiles/{name}` | чтение / обновление / удаление |
| POST | `/api/start/{name}` | запустить Xray с профилем |
| POST | `/api/stop`, `/api/restart` | остановка / перезапуск |
| POST | `/api/test/{name}` | проверка соединения профиля (DNS, TCP, TLS, прокси) |
| GET | `/api/logs?target=error\|access&profile=...&tail=N` | хвост лога |
| GET/POST | `/api/systemproxy` | состояние / включение системного прокси |

## Поддерживаемые протоколы исходящего соединения

VLESS (включая flow `xtls-rprx-vision`, REALITY, TLS), VMess, Trojan, Shadowsocks, Hysteria2 (Xray-core 26.x, имя протокола `hysteria`, требуется бинарник Xray с поддержкой Hysteria), а также режим «напрямую» (freedom). Транспорт: TCP, WebSocket, gRPC, XHTTP, Hysteria (QUIC).