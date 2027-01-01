# xrayGOUI — портативный Web UI-клиент для Xray-core

[![Release](https://img.shields.io/github/v/release/pahaone/xrayGOUI)](https://github.com/pahaone/xrayGOUI/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/pahaone/xrayGOUI/total)](https://github.com/pahaone/xrayGOUI/releases)
[![Platform](https://img.shields.io/badge/platform-Windows%2010%2F11%20%7C%20Linux-blue)](#быстрый-старт)
[![Go](https://img.shields.io/github/go-mod/go-version/pahaone/xrayGOUI)](https://go.dev)
[![License](https://img.shields.io/github/license/pahaone/xrayGOUI)](LICENSE)

*Read this in other languages: [English](README.md)*

**Сайт проекта:** <https://pahaone.github.io/xrayGOUI/> · **Релизы:** <https://github.com/pahaone/xrayGOUI/releases/latest>

**Портативный** клиент ядра [Xray](https://xtls.github.io/en/) с веб-интерфейсом — запускайте **VLESS / REALITY / Hysteria2 / AmneziaWG / SSH / Trojan / Shadowsocks / VMess** на Windows или Linux без установки. Скачайте архив, распакуйте, запустите `xraygoui.exe` (Windows) или `xraygoui` (Linux). Ни Go, ни ручной правки конфигов не требуется.

## Быстрый старт

### Windows

1. **Скачайте** свежий архив [`xraygoui-*-windows-x64.zip`](https://github.com/pahaone/xrayGOUI/releases/latest) (и, при желании проверить, парный `.zip.sha256`) со страницы [Releases](https://github.com/pahaone/xrayGOUI/releases).
2. **Распакуйте** в любую папку — внутри уже есть ядро Xray, geo-данные и веб-интерфейс (папка полностью самодостаточна, в `%APPDATA%` ничего не пишется).
3. **Запустите** `xraygoui.exe` — интерфейс откроется на <http://127.0.0.1:8899> (приложение работает в системном трее). Вставьте ссылку `vless://…` (кнопка 📋) или создайте профиль, нажмите **▶ Запустить** и при необходимости включите **Системный прокси**.

### Linux

1. **Скачайте** свежий архив [`xraygoui-*-linux-x64.zip`](https://github.com/pahaone/xrayGOUI/releases/latest) и контрольную сумму `xraygoui-*-linux-x64.zip.sha256` со страницы [Releases](https://github.com/pahaone/xrayGOUI/releases).
2. **Проверьте и распакуйте** в любую папку:

   ```bash
   sha256sum -c xraygoui-*-linux-x64.zip.sha256
   unzip xraygoui-*-linux-x64.zip
   cd xraygoui
   ```

   Папка самодостаточна (ядро Xray + `geoip.dat`/`geosite.dat` + веб-интерфейс); права на исполнение в архиве сохранены (`xraygoui` и `Xray/xray` — `0755`).
3. **Запустите** `./xraygoui` — интерфейс откроется на <http://127.0.0.1:8899>. В графической сессии появится иконка в трее (через DBus/StatusNotifier); на headless-сервере (без session bus) приложение работает без трея — используйте `-no-browser` и откройте адрес вручную, а останавливайте процесс сигналом `SIGTERM`/`Ctrl+C` (Xray останавливается, запущенный профиль запоминается для автозапуска).

> `xrayGOUI` — портативная папка: ничего не устанавливается в систему, `data/` (профили, настройки) и `geodata/` лежат рядом с исполняемым файлом. На Linux переключатель системного прокси и самообновление из интерфейса доступны только в Windows; сам Xray и веб-интерфейс работают одинаково на обеих платформах.

> Через командную строку ссылки на последнюю сборку отдаёт GitHub API:
> ```powershell
> (Invoke-RestMethod https://api.github.com/repos/pahaone/xrayGOUI/releases/latest).assets.browser_download_url
> ```
> ```bash
> curl -fsSL https://api.github.com/repos/pahaone/xrayGOUI/releases/latest | grep -o '"browser_download_url": "[^"]*"'
> ```

## Установка и обновление одной командой

Откройте **PowerShell** и вставьте строку:

```powershell
irm https://raw.githubusercontent.com/pahaone/xrayGOUI/main/install.ps1 | iex
```

Скрипт скачивается и выполняется в памяти одной командой.

Скрипт спросит, в какую папку установить приложение, — нажмите **Enter**, чтобы использовать текущий каталог PowerShell (папку, из которой запущена команда), или введите другой путь. Затем он скачает последний релиз с GitHub, проверит архив по SHA256, остановит запущенные `xraygoui.exe` / `xray.exe` из этой папки (если они есть) и заменит `xraygoui.exe`, `web\` и `Xray\`. Папки `data\` (профили, настройки) и `geodata\`, а также любые другие файлы не затрагиваются — поэтому одна и та же команда и устанавливает свежую копию, и обновляет существующую. В конце приложение запускается.

При локальном запуске доступны параметры:

```
.\install.ps1 -Path "D:\Apps\xrayGOUI"   — не спрашивать папку установки
.\install.ps1 -NoLaunch                   — не запускать приложение после установки
```

## Поддерживаемые протоколы

**Исходящие:** VLESS (включая flow `xtls-rprx-vision`, **REALITY**, TLS), VMess, Trojan, Shadowsocks, Hysteria2 (Xray-core 26.x), **AmneziaWG (AWG 3.1)**, **SSH** — а также режим «напрямую» (freedom).
**Транспорты:** TCP, WebSocket, gRPC, XHTTP, Hysteria (QUIC).
**Входящий:** один mixed-порт, принимающий и HTTP, и SOCKS5 (по умолчанию `127.0.0.1:10808`).

### AmneziaWG (AWG)

Профили AmneziaWG поднимают туннель **внутри процесса приложения** через [amneziawg-go](https://github.com/amnezia-vpn/amneziawg-go) с пользовательским сетевым стеком (gVisor netstack TUN) — без системного сетевого адаптера, без прав администратора и без установки чего-либо в ОС. Туннель доступен как локальный SOCKS5-порт, через который Xray строит цепочку, поэтому правила маршрутизации, статистика трафика и mixed-порт работают точно так же, как с остальными протоколами. Поддерживается полный набор параметров обфускации AWG 3.1: Jc/Jmin/Jmax, S1–S4, H1–H4, цепочки I1–I5, HeaderProtectionKey, ContentPaddingAddition, тайминги rekey/keepalive, RandomTrailers и DisableCookies. Профили импортируются из ссылок `vpn://` (нативные конфиги Amnezia), `awg://` и `amneziawg://`, а также из подписок; лог туннеля пишется в `data\profiles\<имя>\awg.log`.

### SSH

Профили SSH подключаются к серверу **внутри процесса приложения** через [golang.org/x/crypto/ssh](https://pkg.go.dev/golang.org/x/crypto/ssh) (то же динамическое перенаправление, что у `ssh -D`) и отдают его как локальный SOCKS5-порт, через который Xray строит цепочку — правила маршрутизации, статистика и mixed-порт работают так же, как с остальными протоколами. Аутентификация — пароль (плюс ответы keyboard-interactive для серверов только с PAM) и/или приватный ключ OpenSSH/PEM с необязательной passphrase. Имя сервера разрешается на удалённой стороне; каждые 30 с отправляется `keepalive@openssh.com`, а потерянное соединение переподключается прозрачно.

- **Туннелируется только TCP** — в протоколе SSH нет пересылки UDP. UDP-порт 53 (DNS-запросы Xray) обслуживается как DNS-over-TCP (RFC 1035 §4.2.2) через SSH-сервер, остальной UDP-трафик отбрасывается.
- **Ключ сервера** — по умолчанию принимается любой ключ; укажите поле `sshHostKey`, чтобы закрепить его (`SHA256:…`, `MD5:aa:bb:…` или hex SHA-256) — при несовпадении рукопожатие завершается ошибкой.
- **Ссылки** — `ssh://user:password@host:22#ProfileName` с необязательным параметром `?hostKey=SHA256%3A…` (порт по умолчанию 22; пароль можно не указывать, если используется приватный ключ).
- **Учётные данные** хранятся в `profile.json` профиля открытым текстом, как и остальные параметры исходящего; лог туннеля пишется в `data\profiles\<имя>\ssh.log`.

## Скриншоты

| Главный экран — профили и редактор VLESS/REALITY | Маршрутизация — правила по доменам и гео |
|---|---|
| ![Главный экран](docs/screens/main-ru.png) | ![Окно маршрутизации](docs/screens/routing-ru.png) |

## Возможности

- **Без установки** — одна портативная папка: перенесите на любой ПК с Windows, и всё работает. Данные хранятся в `data\` рядом с исполняемым файлом.
- **Импорт по ссылке** — вставьте share-ссылку `vless://`, `vmess://`, `trojan://`, `ss://`, `hysteria2://`, `vpn://`, `awg://` или `ssh://`, и профиль создастся сам.
- **AmneziaWG без TUN-адаптера** — AWG-туннели работают внутри приложения на пользовательском сетевом стеке: без прав администратора и без изменений системных сетевых настроек.
- **Подписки** — добавьте URL подписки (🔗): профили импортируются и обновляются по расписанию. Каждый профиль показывается под названием инбаунда из его ссылки (`🇫🇮 firstVLESS`, `🇩🇪 deepVLESS`) и в том порядке, в котором их отдаёт подписка; у AmneziaWG-ссылки названия нет вовсе, поэтому её профиль подписывается `AmneziaWG-N` (N — позиция ссылки в подписке). Эмодзи-флаги рисуются как настоящие флаги встроенным `web/fonts/TwemojiCountryFlags.woff2`, поэтому выглядят одинаково в любой системе.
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

- **Бэкенд**: Go (стандартная библиотека + `golang.org/x/sys` для реестра Windows, `golang.org/x/net` для HTTP/2-клиента gRPC API статистики Xray, `fyne.io/systray` + `github.com/godbus/dbus/v5` для системного трея в Windows/Linux, `github.com/amnezia-vpn/amneziawg-go/v3` + gVisor netstack для AmneziaWG-туннелей внутри процесса и `golang.org/x/crypto/ssh` для SSH-клиента внутри процесса).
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
xraygoui.exe -version        — показать версию и выйти
```

Веб-интерфейс: <http://127.0.0.1:8899>

Для остановки нажмите правой кнопкой на иконку в трее и выберите «Завершить» — приложение остановит Xray (если он запущен) и закроется само.

## Структура проекта

```
xrayGOUI\
├── xraygoui.exe        — GUI (веб-сервер)
├── Xray\               — бинарник Xray (+ geoip.dat / geosite.dat, переносятся в geodata\)
├── geodata\            — geoip.dat / geosite.dat (скачиваются автоматически)
├── web\                — фронтенд (index.html, app.js, i18n.js, style.css, favicon.ico, fonts\TwemojiCountryFlags.woff2)
├── data\               — данные приложения (создаётся автоматически)
│   ├── settings.json   — общие настройки (mixed-порт, DNS, маршрутизация, авторизация)
│   ├── geodata.json    — настройки скачивания geo-данных (ссылки, интервал)
│   ├── subscriptions.json — подписки (ссылки, расписание)
│   ├── xraygoui.log    — лог приложения (запуск, очистка осиротевших процессов, автостарт)
│   └── profiles\<имя>\ — профили: profile.json, config.json, логи, статистика
├── cmd\xraygoui\       — точка входа
├── cmd\distbuild\      — сборщик portable-дистрибутива
└── internal\
    ├── config\         — хранилище + генерация конфигурации Xray
    ├── awg\            — AmneziaWG-туннель внутри процесса
    ├── sshtun\         — SSH-туннель внутри процесса (как ssh -D)
    ├── socks5\         — локальный SOCKS5-фронтенд, общий для туннелей
    ├── runner\         — запуск/остановка процесса Xray
    ├── proxy\          — системный прокси ОС (Windows: реестр HKCU)
    ├── tester\         — проверка соединения (DNS, TCP/TLS/SSH, прокси) + тест скорости
    ├── xrayapi\        — минимальный gRPC-клиент stats API Xray
    ├── geodata\        — скачивание и обновление geoip.dat / geosite.dat
    ├── subscription\   — загрузка подписок и синхронизация по расписанию
    ├── xrayupdate\     — проверка релизов ядра Xray + установка/обновление
    ├── appupdate\      — проверка релизов xrayGOUI + обновление по команде
    ├── browser\        — открытие ссылок в браузере по умолчанию
    ├── tray\           — иконка в системном трее и контекстное меню
    ├── version\        — встроенная версия приложения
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

Результат собирается в `dist\xraygoui\` и упаковывается в архив с релизным именем `dist\xraygoui-<версия>-<ос>-<арх>.zip` (например `xraygoui-1.25.0-windows-x64.zip` или `xraygoui-1.25.0-linux-x64.zip`), рядом создаётся контрольная сумма `*.zip.sha256` в формате `sha256sum -c`. Именно эти архивы приложены к каждому [релизу](https://github.com/pahaone/xrayGOUI/releases). Папка полностью самодостаточна: скопируйте её (или распакуйте zip) на целевой компьютер и запустите `xraygoui.exe` (Windows) или `xraygoui` (Linux) — Go и исходный код не нужны.

Флаги:

```
go run ./cmd/distbuild -dist <папка>     — папка вывода (по умолчанию dist)
go run ./cmd/distbuild -skip-zip         — не создавать zip-архив и .sha256
go run ./cmd/distbuild -goos <ос>        — целевая ОС: windows или linux (по умолчанию текущая)
go run ./cmd/distbuild -goarch <арх>     — целевая архитектура: amd64, arm64, 386 (по умолчанию текущая)
go run ./cmd/distbuild -xray-dir <папка> — папка с ядром Xray (по умолчанию Xray/)
```

Сборка кросс-платформенная (`GOOS`/`GOARCH`, `CGO_ENABLED=0`): Linux-дистрибутив можно собрать из Windows и наоборот. Права на исполнение в zip сохраняются (`xraygoui` и `Xray/xray` всегда `0755`), поэтому Linux-архив запускается сразу после распаковки.

Папка `dist\` исключена из git.

## Сборка через GitHub Actions

Релизы собираются автоматически в workflow [`.github/workflows/release.yml`](.github/workflows/release.yml):

- **По тегу `v<версия>`** (например `v1.26.0`) — workflow проверяет, что тег совпадает с [`internal/version/VERSION`](internal/version/VERSION), запускает тесты, собирает дистрибутивы для **Windows x64** и **Linux x64**, прикладывает архивы и `.sha256` к GitHub Release.
- **Вручную** (`Actions → Release → Run workflow`) — выполняются те же шаги, и при успешной сборке Release для версии из `internal/version/VERSION` публикуется (или обновляется) автоматически. Параметр `create_release: false` отключает публикацию (остаются только артефакты), `xray_tag` позволяет указать конкретный тег Xray-core вместо последнего стабильного.

Порядок выпуска версии:

```powershell
.\bump_version.ps1 -Minor      # поднять версию в internal/version/VERSION
git add -A; git commit -m "release v1.26.0"
git tag v1.26.0
git push origin main --tags
```

Ядро Xray в репозиторий не входит: workflow скачивает последний стабильный релиз [XTLS/Xray-core](https://github.com/XTLS/Xray-core/releases) (`Xray-windows-64.zip` / `Xray-linux-64.zip`) и кладёт его файлы в `Xray/` перед сборкой.

> **Особенности Linux-сборки:** системный трей работает через DBus/StatusNotifier. Если session bus недоступен (headless-сервер, SSH, контейнер), приложение запускается без иконки трея в headless-режиме — веб-интерфейс и Xray работают, а процесс штатно завершается по `SIGTERM`/`SIGINT`/Ctrl+C (Xray останавливается, профиль запоминается для автозапуска). Системный прокси и самообновление `xrayGOUI` реализованы только для Windows.

## REST API (кратко)

| Метод | Путь | Назначение |
|---|---|---|
| GET | `/api/status` | состояние Xray, mixed-порт, системный прокси, чужие процессы Xray на mixed-порту |
| GET/PUT | `/api/settings` | общие настройки |
| GET/PUT | `/api/routing` | правила маршрутизации (общие для всех профилей) |
| GET/POST | `/api/profiles` | список / создание профилей (элемент списка содержит `displayName` — название инбаунда из ссылки — и `order` — позицию ссылки в подписке) |
| GET/PUT/DELETE | `/api/profiles/{name}` | чтение / обновление / удаление (в теле `PUT` можно передать `displayName` — новую подпись профиля; само по себе поле не меняет outbound и не перезапускает Xray, пустое значение возвращает показ имени профиля) |
| POST | `/api/profiles/import` | создать профиль из share-ссылки |
| GET | `/api/profiles/{name}/fullconfig` | сгенерированный конфиг Xray (только чтение) |
| POST | `/api/profiles/convert` | конвертация между формой и raw-outbound |
| POST | `/api/start/{name}` | запустить Xray с профилем (если запущен другой профиль — он сначала останавливается) |
| POST | `/api/stop`, `/api/restart` | остановка / перезапуск |
| POST | `/api/test/{name}` | проверка соединения профиля (DNS, TCP/TLS или SSH-рукопожатие, прокси; для UDP-протоколов Hysteria2 и AmneziaWG проверки TCP/TLS пропускаются) |
| GET | `/api/profiles/{name}/stats` | счётчики трафика + последняя проверка соединения / тест скорости |
| POST/GET/DELETE | `/api/profiles/{name}/speedtest` | запуск / опрос / отмена теста скорости скачивания |
| GET | `/api/logs?target=error\|access&profile=...&tail=N` | хвост лога |
| GET/POST | `/api/systemproxy` | состояние / включение системного прокси |
| GET/POST | `/api/subscriptions` | список / создание подписок |
| PUT/DELETE | `/api/subscriptions/{id}` | изменение / удаление подписки |
| POST | `/api/subscriptions/{id}/update` | синхронизировать подписку сейчас |
| GET/PUT | `/api/geodata` | настройки geo-данных / состояние файлов |
| POST | `/api/geodata/update` | скачать `geoip.dat` / `geosite.dat` сейчас |
| GET | `/api/xrayupdate` | состояние ядра Xray и доступное обновление |
| POST | `/api/xrayupdate/check`, `/api/xrayupdate/install` | проверка / установка обновления ядра Xray |
| GET | `/api/appupdate` | состояние обновления xrayGOUI |
| POST | `/api/appupdate/check`, `/api/appupdate/install` | проверка / установка обновления xrayGOUI |

## Лицензия

[Apache-2.0](LICENSE). Проект не связан с авторами Xray-core.
