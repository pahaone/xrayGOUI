'use strict';

// Simple i18n for the xrayGOUI web interface.
// Language is stored in localStorage('lang'); supported: 'ru', 'en'.

const I18N = {
  lang: localStorage.getItem('lang') === 'en' ? 'en' : 'ru',

  dict: {
    ru: {
      'status.loading': 'Загрузка…',
      'status.running': 'Работает: {profile} (PID {pid}, {uptime})',
      'status.stopped': 'Не запущен',
      'status.exitedWithError': 'Xray завершился с ошибкой',
      'status.mixedInfo': 'Mixed-порт: {listen}:{port} (HTTP+SOCKS)',

      'btn.start': '▶ Запустить',
      'btn.start.title': 'Запустить выбранный профиль',
      'btn.stop': '■ Стоп',
      'btn.stop.title': 'Остановить Xray',
      'btn.restart.title': 'Перезапустить',
      'btn.sysproxy': 'Системный прокси',
      'btn.sysproxy.title': 'Использовать mixed-порт как системный прокси',
      'btn.settings.title': 'Настройки',

      'side.profiles': 'Профили',
      'side.add.title': 'Создать профиль',
      'side.import.title': 'Вставить конфигурацию из буфера обмена',
      'side.runningMark': 'Запущен',

      'editor.empty': 'Выберите профиль слева или создайте новый',
      'form.title': 'Профиль: {name}',
      'form.btnTest': '📡 Проверить соединение',
      'form.btnTest.title': 'Проверить соединение с сервером и прокси',
      'form.btnSave': 'Сохранить',
      'form.btnDelete': 'Удалить',
      'form.tabForm': 'Форма',
      'form.tabJson': 'JSON',
      'form.jsonHint': 'Сырой outbound-объект Xray: правьте любые поля (mux, alpn, headers…); поля, неизвестные форме, сохраняются.',
      'form.btnFormat': 'Форматировать',

      'legend.server': 'Сервер',
      'legend.transport': 'Транспорт',
      'legend.security': 'Безопасность',
      'field.protocol': 'Протокол',
      'field.network': 'Сеть',
      'field.security': 'Защита',

      'proto.direct': 'Напрямую (без сервера)',
      'sec.none': 'Без шифрования',
      'sec.tls': 'TLS',
      'sec.reality': 'REALITY',

      'field.address': 'Адрес сервера',
      'field.port': 'Порт',
      'field.userId': 'User ID (UUID)',
      'field.password': 'Пароль',
      'field.ssMethod': 'Метод шифрования',
      'field.ssPassword': 'Пароль (ключ)',
      'field.wsPath': 'Путь (path)',
      'field.wsHost': 'Host (заголовок)',
      'field.grpcService': 'Имя сервиса',
      'field.xhttpPath': 'Путь (path)',
      'field.xhttpHost': 'Host (заголовок)',
      'field.xhttpMode': 'Режим (mode)',
      'field.xhttpExtra': 'Доп. параметры (extra, JSON)',
      'field.serverName': 'SNI (serverName)',
      'field.serverNamesReality': 'SNI (serverNames)',
      'field.publicKey': 'Публичный ключ (publicKey)',
      'field.shortId': 'Short ID (shortId)',
      'field.fingerprint': 'Fingerprint',
      'field.allowInsecure': 'Не проверять сертификат',
      'option.none': '(нет)',

      'test.checking': 'Проверяю соединение…',
      'test.ok': 'Соединение работает',
      'test.errors': 'Есть ошибки — проверьте детали ниже',
      'test.ms': 'мс',
      'test.error': 'Ошибка: {msg}',
      'test.step.dns': 'DNS {address}',
      'test.step.dnsSkipped': 'DNS',
      'test.step.dnsIsIP': 'адрес уже является IP',
      'test.step.directNoServer': 'прямое соединение, сервер не задан',
      'test.step.tcp': 'TCP-подключение {addr}',
      'test.step.tls': 'TLS-handshake ({security})',
      'test.step.viaProxy': 'Запрос через прокси {addr}',
      'test.step.directRequest': 'Запрос напрямую (Xray не запущен)',
      'test.step.unexpected': 'неожиданный ответ: {status}',

      'toast.profileCreated': 'Профиль «{name}» создан',
      'toast.saved': 'Сохранено',
      'toast.profileDeleted': 'Профиль удалён',
      'toast.needAddress': 'Укажите адрес сервера',
      'toast.needPort': 'Укажите порт сервера',
      'toast.needProfileName': 'Введите имя профиля',
      'toast.needLink': 'Вставьте ссылку конфигурации',
      'toast.needProfile': 'Сначала выберите профиль',
      'toast.xrayStarted': 'Xray запущен',
      'toast.xrayStopped': 'Xray остановлен',
      'toast.xrayRestarted': 'Xray перезапущен',
      'toast.sysproxyOn': 'Системный прокси включён ({server})',
      'toast.sysproxyOff': 'Системный прокси выключен',
      'toast.settingsSaved': 'Настройки сохранены',
      'toast.badXhttpExtra': 'Поле extra (JSON) заполнено некорректно',
      'toast.badOutboundJson': 'Некорректный JSON outbound',

      'confirm.deleteProfile': 'Удалить профиль «{name}»?',
      'confirm.discardJson': 'Несохранённые изменения JSON будут потеряны. Перейти к форме?',

      'logs.title': 'Логи',
      'logs.auto': 'автообновление',
      'logs.refresh': 'Обновить',
      'logs.resize': 'Потяните, чтобы изменить размер',
      'logs.noProfile': '(профиль не выбран)',
      'logs.empty': '(пусто)',
      'logs.error': 'Ошибка: {msg}',

      'settings.title': 'Настройки',
      'settings.mixedPort': 'Mixed-порт (HTTP + SOCKS)',
      'settings.mixedListen': 'Адрес прослушивания',
      'settings.auth': 'Авторизация',
      'settings.authNo': 'Без пароля',
      'settings.authPass': 'Логин и пароль',
      'settings.login': 'Логин',
      'settings.password': 'Пароль',
      'settings.udp': 'Поддержка UDP',
      'settings.logLevel': 'Уровень логирования',
      'settings.dns': 'DNS-серверы (через запятую)',
      'settings.hint': 'При изменении настроек запущенный Xray будет перезапущен.',
      'settings.cancel': 'Отмена',
      'settings.save': 'Сохранить',

      'nameDialog.title': 'Новый профиль',
      'nameDialog.nameLabel': 'Имя профиля (латиница, цифры, . _ -)',
      'nameDialog.create': 'Создать',
      'nameDialog.cancel': 'Отмена',

      'importDialog.title': 'Вставка конфигурации',
      'importDialog.linkLabel': 'Ссылка конфигурации (vless://, vmess://, trojan://, ss://)',
      'importDialog.linkPlaceholder': 'vless://... (можно вставить из буфера: Ctrl+V)',
      'importDialog.nameLabel': 'Имя профиля (необязательно — по умолчанию из ссылки)',
      'importDialog.import': 'Импортировать',
      'importDialog.cancel': 'Отмена',

      'err.profileNotFound': 'профиль не найден',
      'err.portRange': 'mixed-порт должен быть от 1 до 65535',
      'err.logLevel': 'недопустимый уровень логирования (debug | info | warning | error | none)',
      'err.emptyProfileName': 'не задано имя профиля',
      'err.profileExists': 'профиль с таким именем уже существует',
      'err.badShareLink': 'не удалось разобрать ссылку: {msg}',
      'err.cannotDeleteRunning': 'нельзя удалить профиль, который сейчас запущен',
      'err.badPort': 'порт сервера должен быть от 1 до 65535 (получено {port})',
      'err.badOutbound': 'некорректный outbound: ожидается JSON-объект',
      'err.noRunningProfile': 'нет запущенного профиля для перезапуска',
      'err.startFailed': 'Xray не запустился: {msg}',
      'err.unknown': 'неизвестная ошибка',

      'time.sec': 'с',
      'time.min': 'мин',
      'time.hr': 'ч',
    },
    en: {
      'status.loading': 'Loading…',
      'status.running': 'Running: {profile} (PID {pid}, {uptime})',
      'status.stopped': 'Not running',
      'status.exitedWithError': 'Xray exited with an error',
      'status.mixedInfo': 'Mixed port: {listen}:{port} (HTTP+SOCKS)',

      'btn.start': '▶ Start',
      'btn.start.title': 'Start the selected profile',
      'btn.stop': '■ Stop',
      'btn.stop.title': 'Stop Xray',
      'btn.restart.title': 'Restart',
      'btn.sysproxy': 'System proxy',
      'btn.sysproxy.title': 'Use the mixed port as the system proxy',
      'btn.settings.title': 'Settings',

      'side.profiles': 'Profiles',
      'side.add.title': 'Create profile',
      'side.import.title': 'Paste a configuration from the clipboard',
      'side.runningMark': 'Running',

      'editor.empty': 'Select a profile on the left or create a new one',
      'form.title': 'Profile: {name}',
      'form.btnTest': '📡 Test connection',
      'form.btnTest.title': 'Check the connection to the server and proxy',
      'form.btnSave': 'Save',
      'form.btnDelete': 'Delete',
      'form.tabForm': 'Form',
      'form.tabJson': 'JSON',
      'form.jsonHint': 'Raw Xray outbound object: edit any field (mux, alpn, headers…); fields unknown to the form are preserved.',
      'form.btnFormat': 'Format',

      'legend.server': 'Server',
      'legend.transport': 'Transport',
      'legend.security': 'Security',
      'field.protocol': 'Protocol',
      'field.network': 'Network',
      'field.security': 'Security',

      'proto.direct': 'Direct (no server)',
      'sec.none': 'No encryption',
      'sec.tls': 'TLS',
      'sec.reality': 'REALITY',

      'field.address': 'Server address',
      'field.port': 'Port',
      'field.userId': 'User ID (UUID)',
      'field.password': 'Password',
      'field.ssMethod': 'Encryption method',
      'field.ssPassword': 'Password (key)',
      'field.wsPath': 'Path',
      'field.wsHost': 'Host (header)',
      'field.grpcService': 'Service name',
      'field.xhttpPath': 'Path',
      'field.xhttpHost': 'Host (header)',
      'field.xhttpMode': 'Mode',
      'field.xhttpExtra': 'Advanced (extra, JSON)',
      'field.serverName': 'SNI (serverName)',
      'field.serverNamesReality': 'SNI (serverNames)',
      'field.publicKey': 'Public key (publicKey)',
      'field.shortId': 'Short ID (shortId)',
      'field.fingerprint': 'Fingerprint',
      'field.allowInsecure': "Don't verify certificate",
      'option.none': '(none)',

      'test.checking': 'Testing connection…',
      'test.ok': 'Connection works',
      'test.errors': 'There are errors — see details below',
      'test.ms': 'ms',
      'test.error': 'Error: {msg}',
      'test.step.dns': 'DNS {address}',
      'test.step.dnsSkipped': 'DNS',
      'test.step.dnsIsIP': 'address is already an IP',
      'test.step.directNoServer': 'direct connection, no server set',
      'test.step.tcp': 'TCP connection {addr}',
      'test.step.tls': 'TLS handshake ({security})',
      'test.step.viaProxy': 'Request via proxy {addr}',
      'test.step.directRequest': 'Direct request (Xray is not running)',
      'test.step.unexpected': 'unexpected response: {status}',

      'toast.profileCreated': 'Profile «{name}» created',
      'toast.saved': 'Saved',
      'toast.profileDeleted': 'Profile deleted',
      'toast.needAddress': 'Enter the server address',
      'toast.needPort': 'Enter the server port',
      'toast.needProfileName': 'Enter a profile name',
      'toast.needLink': 'Paste a configuration link',
      'toast.needProfile': 'Select a profile first',
      'toast.xrayStarted': 'Xray started',
      'toast.xrayStopped': 'Xray stopped',
      'toast.xrayRestarted': 'Xray restarted',
      'toast.sysproxyOn': 'System proxy enabled ({server})',
      'toast.sysproxyOff': 'System proxy disabled',
      'toast.settingsSaved': 'Settings saved',
      'toast.badXhttpExtra': 'The extra field (JSON) is invalid',
      'toast.badOutboundJson': 'Invalid outbound JSON',

      'confirm.deleteProfile': 'Delete profile «{name}»?',
      'confirm.discardJson': 'Unsaved JSON changes will be lost. Switch to the form?',

      'logs.title': 'Logs',
      'logs.auto': 'auto-refresh',
      'logs.refresh': 'Refresh',
      'logs.resize': 'Drag to resize',
      'logs.noProfile': '(no profile selected)',
      'logs.empty': '(empty)',
      'logs.error': 'Error: {msg}',

      'settings.title': 'Settings',
      'settings.mixedPort': 'Mixed port (HTTP + SOCKS)',
      'settings.mixedListen': 'Listen address',
      'settings.auth': 'Authentication',
      'settings.authNo': 'No password',
      'settings.authPass': 'Username and password',
      'settings.login': 'Username',
      'settings.password': 'Password',
      'settings.udp': 'UDP support',
      'settings.logLevel': 'Log level',
      'settings.dns': 'DNS servers (comma separated)',
      'settings.hint': 'Changing settings restarts the running Xray.',
      'settings.cancel': 'Cancel',
      'settings.save': 'Save',

      'nameDialog.title': 'New profile',
      'nameDialog.nameLabel': 'Profile name (latin, digits, . _ -)',
      'nameDialog.create': 'Create',
      'nameDialog.cancel': 'Cancel',

      'importDialog.title': 'Import configuration',
      'importDialog.linkLabel': 'Configuration link (vless://, vmess://, trojan://, ss://)',
      'importDialog.linkPlaceholder': 'vless://... (paste from clipboard: Ctrl+V)',
      'importDialog.nameLabel': 'Profile name (optional — taken from the link by default)',
      'importDialog.import': 'Import',
      'importDialog.cancel': 'Cancel',

      'err.profileNotFound': 'profile not found',
      'err.portRange': 'mixed port must be between 1 and 65535',
      'err.logLevel': 'invalid log level (debug | info | warning | error | none)',
      'err.emptyProfileName': 'profile name is not set',
      'err.profileExists': 'a profile with this name already exists',
      'err.badShareLink': 'failed to parse the link: {msg}',
      'err.cannotDeleteRunning': 'cannot delete a profile that is currently running',
      'err.badPort': 'server port must be between 1 and 65535 (got {port})',
      'err.badOutbound': 'invalid outbound: a JSON object is expected',
      'err.noRunningProfile': 'no running profile to restart',
      'err.startFailed': 'Xray failed to start: {msg}',
      'err.unknown': 'unknown error',

      'time.sec': 's',
      'time.min': 'min',
      'time.hr': 'h',
    },
  },

  t(key, args) {
    const d = this.dict[this.lang] || this.dict.ru;
    let s = d[key];
    if (s === undefined) s = this.dict.ru[key] ?? key;
    if (args) {
      for (const [k, v] of Object.entries(args)) {
        s = s.replaceAll('{' + k + '}', String(v));
      }
    }
    return s;
  },

  setLang(lang) {
    if (!this.dict[lang]) return;
    this.lang = lang;
    localStorage.setItem('lang', lang);
    document.documentElement.lang = lang;
    this.apply();
  },

  // Apply translations to all elements with data-i18n* attributes.
  apply() {
    document.querySelectorAll('[data-i18n]').forEach((el) => {
      el.textContent = this.t(el.getAttribute('data-i18n'));
    });
    document.querySelectorAll('[data-i18n-title]').forEach((el) => {
      el.title = this.t(el.getAttribute('data-i18n-title'));
    });
    document.querySelectorAll('[data-i18n-placeholder]').forEach((el) => {
      el.placeholder = this.t(el.getAttribute('data-i18n-placeholder'));
    });
  },
};