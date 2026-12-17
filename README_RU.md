# xrayGOUI — портативный Web UI-клиент для Xray-core

[![Release](https://img.shields.io/github/v/release/pahaone/xrayGOUI)](https://github.com/pahaone/xrayGOUI/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/pahaone/xrayGOUI/total)](https://github.com/pahaone/xrayGOUI/releases)
[![Platform](https://img.shields.io/badge/platform-Windows%2010%2F11-blue)](#быстрый-старт)
[![Go](https://img.shields.io/github/go-mod/go-version/pahaone/xrayGOUI)](https://go.dev)
[![License](https://img.shields.io/github/license/pahaone/xrayGOUI)](LICENSE)

*Read this in other languages: [English](README.md)*

**Портативный** клиент ядра [Xray](https://xtls.github.io/en/) с веб-интерфейсом — запускайте **VLESS / REALITY / Hysteria2 / Trojan / Shadowsocks / VMess** на Windows без установки. Скачайте архив, распакуйте, запустите `xraygoui.exe`. Ни Go, ни ручной правки конфигов не требуется.

## Быстрый старт

1. **Скачайте** свежий архив [`xraygoui-*-windows-x64.zip`](https://github.com/pahaone/xrayGOUI/releases/latest) со страницы [Releases](https://github.com/pahaone/xrayGOUI/releases).
2. **Распакуйте** в любую папку — внутри уже есть ядро Xray, geo-данные и веб-интерфейс (папка полностью самодостаточна, в `%APPDATA%` ничего не пишется).
3. **Запустите** `xraygoui.exe` — интерфейс откроется на <http://127.0.0.1:8899>. Вставьте ссылку `vless://…` (кнопка 📋) или создайте профиль, нажмите **▶ Запустить** и при необходимости включите **Системный прокси**.

> Через командную строку ссылку на последнюю сборку отдаёт GitHub API:
> ```powershell
> (Invoke-RestMethod https://api.github.com/repos/pahaone/xrayGOUI/releases/latest).assets.browser_download_url
> ```

## Установка и обновление одной командой

Откройте **PowerShell** и вставьте строку:

```powershell
irm https://raw.githubusercontent.com/pahaone/xrayGOUI/main/install.ps1 -OutFile $env:TEMP\xrayGOUI-install.ps1; & $env:TEMP\xrayGOUI-install.ps1
```

Скрипт сохраняется в файл и запускается из него — в отличие от `irm ... | iex`, такая команда не блокируется Windows Defender.

Скрипт спросит, в какую папку установить приложение, — нажмите **Enter**, чтобы использовать текущий каталог PowerShell (папку, из которой запущена команда), или введите другой путь. Затем он скачает последний релиз с GitHub, проверит архив по SHA256, остановит запущенные `xraygoui.exe` / `xray.exe` из этой папки (если они есть) и заменит `xraygoui.exe`, `web\` и `Xray\`. Папки `data\` (профили, настройки) и `geodata\`, а также любые другие файлы не затрагиваются — поэтому одна и та же команда и устанавливает свежую копию, и обновляет существующую. В конце приложение запускается.

При локальном запуске доступны параметры:

```
.\install.ps1 -Path "D:\Apps\xrayGOUI"   — не спрашивать папку установки
.\install.ps1 -NoLaunch                   — не запускать приложение после установки
```

## Поддерживаемые протоколы

**Исходящие:** VLESS (включая flow `xtls-rprx-vision`, **REALITY**, TLS), VMess, Trojan, Shadowsocks, Hysteria2 (Xray-core 26.x) — а также режим «напрямую» (freedom).
**Транспорты:** TCP, WebSocket, gRPC, XHTTP, Hysteria (QUIC).
**Входящий:** один mixed-порт, принимающий и HTTP, и SOCKS5 (по умолчанию `127.0.0.1:10808`).

## Скриншоты

| Главный экран — профили и редактор VLESS/REALITY | Маршрутизация — правила по доменам и гео |
|---|---|
| ![Главный экран](docs/screens/main-ru.png) | ![Окно маршрутизации](docs/screens/routing-ru.png) |

## Возможности

- **Без установки** — одна портативная папка: перенесите на любой ПК с Windows, и всё работает. Данные хранятся в `data\` рядом с исполняемым файлом.
- **Импорт по ссылке** — вставьте share-ссылку `vless://`, `vmess://`, `trojan://` или `ss://`, и профиль создастся сам.
- **Подписки** — добавьте URL подписки (🔗): профили импортируются и обновляются по расписанию.
- **Правила маршрутизации** — окно 🔀 разделяет трафик по доменам, тегам `geosite.dat` / `geoip.dat`, IP/CIDR, портам, протоколам и сети: блокировать, пускать напрямую или через прокси. Два пресета (приватные сети, BitTorrent) включены по умолчанию.
- **Живая статистика и тест скорости** — счётчики uplink/downlink по каждому профилю напрямую из gRPC API Xray, плюс встроенный ⚡ тест скорости скачивания через работающий прокси.
- **Автообновление geo-данных** — `geoip.dat` / `geosite.dat` скачиваются и обновляются сами.
- **Обновление ядра Xray** — проверка релизов на GitHub раз в сутки и установка `xray.exe` в один клик (с проверкой SHA256).
- **Обновление xrayGOUI** — проверка выхода новых версий на GitHub раз в сутки; обновление устанавливается только по команде пользователя (скачивание, проверка SHA256, перезапуск с сохранением `data\` и `geodata\`).
- **Системный трей** — иконка рядом с часами; правая кнопка → «Открыть интерфейс» / «Завершить».
- **Локально и безопасно** — сервер слушает только loopback, есть защита от CSRF и DNS rebinding, строгая CSP.
- **Двуязычный интерфейс** — переключение RU / EN в шапке.

<details>
<summary>Под капотом</summary>

- **Бэкенд**: Go (только стандартная библиотека + `golang.org/x/sys` для реестра Windows и `golang.org/x/net` для HTTP/2-клиента gRPC API статистики Xray).
- **Фронтенд**: обычные HTML/CSS/JS в папке `web\` — лежат в открытом виде, редактируются на лету без пересборки.
- **Версионирование**: семантические версии `MAJOR.MINOR.PATCH`; версия программы и версия ядра Xray отображаются бейджами в шапке, доступны через `xraygoui.exe -version` и `GET /api/status`. Правила — в [VERSIONING.md](VERSIONING.md).

</details>

## Обновление xrayGOUI из приложения

Приложение раз в сутки (и при старте) проверяет на GitHub, не вышла ли новая версия xrayGOUI; ничего не скачивается и не устанавливается автоматически. При наличии обновления на бейдже версии в шапке появляется жёлтая метка «⚠». Нажмите на бейдж версии программы, чтобы открыть окно «Обновление xrayGOUI», и нажмите **Обновить** — только после этого архив релиза будет скачан с [GitHub](https://github.com/pahaone/xrayGOUI/releases), проверен по SHA256, распакован, а файлы приложения (`xraygoui.exe`, `web\`, `Xray\` и др.) заменены. Папки `data\` и `geodata\` не затрагиваются. Приложение закроется, обновится и запустится заново; страница интерфейса автоматически перезагрузится. Обновление из интерфейса поддерживается в Windows (x64).

## Ядро Xray: установка и обновление из приложения

В portable-архиве уже есть рабочее ядро Xray. Когда выходит свежий релиз, приложение проверяет GitHub раз в сутки и предлагает обновить: нажмите на бейдж версии Xray в шапке и выберите «Обновить» — архив скачается с официальной страницы релизов [XTLS/Xray-core](https://github.com/XTLS/Xray-core), будет проверен по SHA256-дайджесту из GitHub и помещён в папку `Xray\`. Запущенный Xray перезапустится автоматически.

Если вы собираете программу из исходников, ядро **не** входит в репозиторий — возьмите `Xray-windows-64.zip` со [страницы релизов](https://github.com/XTLS/Xray-core/releases) и распакуйте в папку `Xray\` рядом с `xraygoui.exe` (или просто нажмите «Установить» на бейдже версии).

## Командная строка

```
xraygoui.exe                 — запустить и открыть браузер
xraygoui.exe -no-browser     — без автооткрытия браузера
xraygoui.exe -port 9000      — изменить порт веб-интерфейса
xraygoui.exe -root <папка>   — корень приложения (по умолчанию — папка .exe)
xraygoui.exe -data-dir <папка> — папка данных (по умолчанию <root>\data)
```

Веб-интерфейс: <http://127.0.0.1:8899>

Для остановки нажмите правой кнопкой на иконку в трее и выберите «Завершить» — приложение остановит Xray (если он запущен) и закроется само.

## Структура проекта

```
xrayGOUI\
├── xraygoui.exe        — GUI (веб-сервер)
├── Xray\               — бинарник Xray (+ geoip.dat / geosite.dat, переносятся в geodata\)
├── geodata\            — geoip.dat / geosite.dat (скачиваются автоматически)
├── web\                — фронтенд (index.html, app.js, style.css, favicon.ico)
├── data\               — данные приложения (создаётся автоматически)
│   ├── settings.json   — общие настройки (mixed-порт, DNS, авторизация)
│   ├── geodata.json    — настройки скачивания geo-данных (ссылки, интервал)
│   └── profiles\<имя>\ — профили: profile.json, config.json, access.log, error.log
├── cmd\xraygoui\       — точка входа
├── cmd\distbuild\      — сборщик portable-дистрибутива
└── internal\
    ├── config\         — хранилище + генерация конфигурации Xray
    ├── runner\         — запуск/остановка процесса Xray
    ├── proxy\          — системный прокси ОС (Windows: реестр HKCU)
    ├── tester\         — проверка соединения (DNS, TCP, TLS, прокси)
    ├── xrayapi\        — минимальный gRPC-клиент stats API Xray
    ├── xrayupdate\     — проверка релизов ядра Xray + установка/обновление
    ├── appupdate\      — проверка релизов xrayGOUI + обновление по команде
    ├── browser\        — открытие ссылок в браузере по умолчанию
    ├── tray\           — иконка в системном трее и контекстное меню
    └── server\         — HTTP-сервер и REST API
```

## Сборка из исходников

```
go build -ldflags "-H=windowsgui" -o xraygoui.exe ./cmd/xraygoui
```

Флаг `-H=windowsgui` скрывает окно консоли на Windows (приложение живёт в системном трее); без него будет показано и окно консоли.

Примечание: папка `Xray\` не входит в git-репозиторий, поэтому скачайте [Xray-core](https://github.com/XTLS/Xray-core) вручную (см. выше) — это нужно и для запуска, и для `distbuild`, который копирует `Xray\` в дистрибутив.

## Сборка portable-дистрибутива

Чтобы собрать готовый к переносу дистрибутив (исполняемый файл + веб-интерфейс + Xray):

```
go run ./cmd/distbuild
```

Результат собирается в `dist\xraygoui\` и упаковывается в `dist\xraygoui-dist.zip` — именно этот архив приложен к каждому [релизу](https://github.com/pahaone/xrayGOUI/releases). Папка полностью самодостаточна: скопируйте её (или распакуйте zip) на любой компьютер с Windows и запустите `xraygoui.exe` — Go и исходный код не нужны.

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
| GET/PUT | `/api/routing` | правила маршрутизации (общие для всех профилей) |
| GET/POST | `/api/profiles` | список / создание профилей |
| GET/PUT/DELETE | `/api/profiles/{name}` | чтение / обновление / удаление |
| POST | `/api/profiles/import` | создать профиль из share-ссылки |
| POST | `/api/start/{name}` | запустить Xray с профилем |
| POST | `/api/stop`, `/api/restart` | остановка / перезапуск |
| POST | `/api/test/{name}` | проверка соединения профиля (DNS, TCP, TLS, прокси) |
| GET | `/api/profiles/{name}/stats` | счётчики трафика + последняя проверка соединения / тест скорости |
| POST/GET/DELETE | `/api/profiles/{name}/speedtest` | запуск / опрос / отмена теста скорости скачивания |
| GET | `/api/logs?target=error\|access&profile=...&tail=N` | хвост лога |
| GET/POST | `/api/systemproxy` | состояние / включение системного прокси |
| GET/POST/PUT/DELETE | `/api/subscriptions` | управление подписками |
| GET/POST | `/api/xrayupdate` | проверка / установка обновления ядра Xray |
| GET/POST | `/api/appupdate` | проверка / установка обновления xrayGOUI |

## Лицензия

[Apache-2.0](LICENSE). Проект не связан с авторами Xray-core.
