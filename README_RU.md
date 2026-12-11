# xrayGOUI

*Read this in other languages: [English](README.md)*

Портативный веб-интерфейс для настройки и запуска [Xray](https://xtls.github.io/en/) в качестве клиентского прокси.

- **Бэкенд**: Go (только стандартная библиотека + `golang.org/x/sys` для реестра Windows).
- **Фронтенд**: обычные HTML/CSS/JS в папке `web\` — лежат в открытом виде, редактируются на лету без пересборки.
- **Portable**: все данные хранятся в папке `data\` рядом с исполняемым файлом. Ничего не пишется в `%APPDATA%`.
- **Mixed-порт**: Xray запускается с socks-inbound, который принимает и HTTP-, и SOCKS-прокси на одном порту (по умолчанию `127.0.0.1:10808`).

## Структура

```
xrayGOUI\
├── xraygoui.exe        — GUI (веб-сервер)
├── Xray\               — бинарник Xray + geoip.dat / geosite.dat
├── web\                — фронтенд (index.html, app.js, style.css)
├── data\               — данные приложения (создаётся автоматически)
│   ├── settings.json   — общие настройки (mixed-порт, DNS, авторизация)
│   └── profiles\<имя>\ — профили: profile.json, config.json, access.log, error.log
├── cmd\xraygoui\       — точка входа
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

VLESS (включая flow `xtls-rprx-vision`, REALITY, TLS), VMess, Trojan, Shadowsocks, а также режим «напрямую» (freedom). Транспорт: TCP, WebSocket, gRPC, XHTTP.