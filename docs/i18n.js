'use strict';

// Localization for the xrayGOUI landing page (docs/index.html, GitHub Pages).
// English is the default language and lives in the markup itself (good for SEO);
// Russian comes from the dictionary below. The choice is remembered in
// localStorage('lang') - the same key the web UI uses. Release data and the
// version badge are handled by the page script, not here.

const I18N = {
  site: 'https://pahaone.github.io/xrayGOUI/',
  lang: 'en',

  // Texts rendered by the page script itself (version badge, release line).
  str: {
    en: {
      badgeFallback: 'Portable • Windows & Linux • Go',
      badgeVersion: 'v{tag} • Portable • Windows & Linux',
      relFallback: 'Latest release assets and SHA256 digests are on the Releases page.',
      relLatest: 'Latest release: v{tag} — Windows x64 ({win}) · Linux x64 ({lin})',
      relLatestPlain: 'Latest release: v{tag}',
      size: '{mb} MB'
    },
    ru: {
      badgeFallback: 'Portable • Windows & Linux • Go',
      badgeVersion: 'v{tag} • Portable • Windows & Linux',
      relFallback: 'Файлы последнего релиза и контрольные суммы SHA256 — на странице Releases.',
      relLatest: 'Последний релиз: v{tag} — Windows x64 ({win}) · Linux x64 ({lin})',
      relLatestPlain: 'Последний релиз: v{tag}',
      size: '{mb} МБ'
    }
  },

  // Russian translations (English is taken from the markup itself).
  dict: {
    ru: {
      'meta.title': 'xrayGOUI — портативный Web UI-клиент для Xray-core (VLESS, REALITY, AmneziaWG)',
      'meta.description': 'Портативный GUI и веб-интерфейс для клиента Xray-core на Windows и Linux. VLESS, REALITY, Hysteria2, AmneziaWG (AWG 3.1), SSH, Trojan, VMess и Shadowsocks — без установки и без прав администратора.',
      'meta.ogTitle': 'xrayGOUI — портативный Web UI-клиент для Xray-core',
      'meta.ogDescription': 'Запускайте VLESS, REALITY, Hysteria2 и AmneziaWG на Windows или Linux из одной портативной папки. Без установки, без прав администратора и без ручной правки JSON-конфигов.',

      'hero.subtitle': 'Портативный GUI и веб-интерфейс для <strong>Xray-core</strong>. Запускайте VLESS, REALITY, Hysteria2, AmneziaWG и SSH на Windows и Linux — без установки, без прав администратора и без ручной правки JSON-конфигов.',
      'hero.dlWin': 'Скачать для Windows (x64)',
      'hero.dlLinux': 'Скачать для Linux (x64)',
      'hero.github': 'Репозиторий на GitHub',

      'shot.main.alt': 'Главный экран xrayGOUI с профилем VLESS + REALITY',
      'shot.main.caption': 'Главный экран — профили, редактор VLESS / REALITY, счётчики трафика в реальном времени и переключение профилей в один клик.',

      'card1.title': 'Все современные протоколы',
      'card1.desc': 'VLESS (XTLS-RPRX-Vision, REALITY, TLS), VMess, Trojan, Shadowsocks, Hysteria2, AmneziaWG (AWG 3.1) и SSH.',
      'card2.title': 'AmneziaWG без TUN-адаптера',
      'card2.desc': 'Туннели AWG работают внутри приложения на userspace-сетевом стеке — без прав администратора, без изменений в системе и без установки чего-либо в ОС.',
      'card3.title': 'По-настоящему портативно',
      'card3.desc': 'Одна папка с ядром Xray, geo-данными и веб-интерфейсом. Профили, настройки и логи лежат в data\\ рядом с исполняемым файлом — в %APPDATA% ничего не пишется.',
      'card4.title': 'Правила маршрутизации',
      'card4.desc': 'Разделение трафика по домену, тегу geosite.dat / geoip.dat, IP/CIDR, порту, протоколу или сети: блокировать, пустить напрямую или через прокси.',
      'card5.title': 'Статистика и speed test',
      'card5.desc': 'Счётчики up/down по каждому профилю прямо из gRPC API Xray плюс встроенный тест скорости загрузки через запущенный прокси.',
      'card6.title': 'Локально и безопасно',
      'card6.desc': 'Слушает только loopback (127.0.0.1:8899), защита от CSRF и DNS-rebinding, строгий CSP. Интерфейс на русском и английском.',

      'install.title': 'Установка или обновление одной командой (Windows, PowerShell)',
      'install.hint': 'Скрипт спросит папку установки (Enter — использовать текущую), скачает последний релиз с GitHub, проверит архив по SHA256, остановит запущенные xraygoui.exe / xray.exe и заменит xraygoui.exe, web\\ и Xray\\. Папки data\\ (профили, настройки), geodata\\ и остальные файлы не затрагиваются — одной и той же командой можно и поставить свежую копию, и обновить существующую.',
      'install.copy': 'Копировать команду',
      'install.copied': 'Скопировано!',
      'install.source': 'Открыть install.ps1',

      'quick.title': 'Быстрый старт без скрипта',
      'quick.win.title': 'Windows',
      'quick.win.1': '<strong>Скачайте</strong> последний архив <code>xraygoui-*-windows-x64.zip</code> (и, если хотите проверить, парный <code>.zip.sha256</code>) со страницы Releases.',
      'quick.win.2': '<strong>Распакуйте</strong> его в любую папку: внутри уже есть ядро Xray, geo-данные и веб-интерфейс (папка полностью самодостаточна, в <code>%APPDATA%</code> ничего не пишется).',
      'quick.win.3': '<strong>Запустите</strong> <code>xraygoui.exe</code> — интерфейс откроется на <a href="http://127.0.0.1:8899">127.0.0.1:8899</a>, приложение работает в системном трее. Вставьте ссылку <code>vless://…</code> (кнопка 📋) или создайте профиль, нажмите <strong>▶ Запустить</strong> и включите переключатель <strong>Системный прокси</strong>.',
      'quick.linux.title': 'Linux',
      'quick.linux.1': '<strong>Скачайте</strong> <code>xraygoui-*-linux-x64.zip</code> и его <code>.zip.sha256</code> со страницы Releases.',
      'quick.linux.2': '<strong>Проверьте и распакуйте</strong> его в любую папку:',
      'quick.linux.3': '<strong>Запустите</strong> <code>./xraygoui</code> — интерфейс откроется на <a href="http://127.0.0.1:8899">127.0.0.1:8899</a>. В графической сессии появится иконка в трее (DBus / StatusNotifier); на headless-сервере приложение работает без трея — используйте <code>-no-browser</code> и останавливайте процесс через <code>SIGTERM</code> / Ctrl+C.',
      'quick.note': 'На Linux переключатель системного прокси и самообновление из интерфейса доступны только в Windows; сам Xray и веб-интерфейс работают одинаково на обеих платформах.',

      'proto.title': 'Поддерживаемые протоколы и транспорты',
      'proto.outbounds': 'Исходящие',
      'proto.outbounds.value': 'VLESS (включая flow <code>xtls-rprx-vision</code>, REALITY, TLS), VMess, Trojan, Shadowsocks, Hysteria2, AmneziaWG (AWG 3.1), SSH и прямой (freedom) выход.',
      'proto.transports': 'Транспорты',
      'proto.transports.value': 'TCP, WebSocket, gRPC, XHTTP, Hysteria (QUIC).',
      'proto.inbound': 'Входящий',
      'proto.inbound.value': 'Один mixed-порт, обслуживающий сразу HTTP и SOCKS5 (по умолчанию <code>127.0.0.1:10808</code>) — включайте его как системный прокси или указывайте в приложениях.',
      'proto.import': 'Импорт и подписки',
      'proto.import.value': 'Вставьте ссылку <code>vless://</code>, <code>vmess://</code>, <code>trojan://</code>, <code>ss://</code>, <code>hysteria2://</code>, <code>vpn://</code>, <code>awg://</code> или <code>ssh://</code> — либо добавьте URL подписки, и профили будут импортированы и обновляться по расписанию; каждый профиль показывается под названием инбаунда из его ссылки (эмодзи-флаги — как настоящие флаги) в порядке подписки.',
      'proto.updates': 'Обновления',
      'proto.updates.value': 'Приложение раз в день проверяет GitHub на новый релиз ядра Xray и новую сборку xrayGOUI; установка — только по вашей команде, после проверки SHA256, с сохранением <code>data\\</code> и <code>geodata\\</code>. Файлы <code>geoip.dat</code> / <code>geosite.dat</code> обновляются автоматически.',

      'gallery.title': 'Скриншоты',
      'shot.gallery.main.alt': 'Главный экран xrayGOUI',
      'shot.gallery.main.caption': 'Главный экран — профили и редактор VLESS / REALITY',
      'shot.gallery.routing.alt': 'Диалог маршрутизации xrayGOUI',
      'shot.gallery.routing.caption': 'Диалог маршрутизации — правила по домену, geosite / geoip, IP/CIDR, порту и протоколу',

      'links.releases': 'Все релизы',
      'links.readme': 'Документация (README)',
      'links.changelog': 'Список изменений',
      'links.license': 'Лицензия (Apache-2.0)',

      'footer.license': 'Лицензия <a href="https://github.com/pahaone/xrayGOUI/blob/main/LICENSE">Apache-2.0</a> · исходный код на <a href="https://github.com/pahaone/xrayGOUI">GitHub (pahaone/xrayGOUI)</a>',
      'footer.disclaimer': 'Проект не связан с авторами Xray-core.'
    }
  },

  // English originals collected from the markup on the first apply().
  originals: null,

  qsa(selector) {
    return Array.prototype.slice.call(document.querySelectorAll(selector));
  },

  hasKey(obj, key) {
    return Object.prototype.hasOwnProperty.call(obj, key);
  },

  metaContent(name) {
    const el = document.querySelector('meta[name="' + name + '"]');
    return el ? (el.getAttribute('content') || '') : '';
  },

  setMetaContent(name, value) {
    const el = document.querySelector('meta[name="' + name + '"]');
    if (el && value) el.setAttribute('content', value);
  },

  propertyContent(prop) {
    const el = document.querySelector('meta[property="' + prop + '"]');
    return el ? (el.getAttribute('content') || '') : '';
  },

  setPropertyContent(prop, value) {
    const el = document.querySelector('meta[property="' + prop + '"]');
    if (el && value) el.setAttribute('content', value);
  },

  // English is the default language; only an explicit choice of 'ru' switches it.
  detect() {
    let fromQuery = '';
    try {
      fromQuery = (new URLSearchParams(window.location.search).get('lang') || '').toLowerCase();
    } catch (e) { fromQuery = ''; }
    if (fromQuery === 'ru' || fromQuery === 'en') return fromQuery;
    try {
      if (window.localStorage.getItem('lang') === 'ru') return 'ru';
    } catch (e) { /* localStorage may be unavailable (file://, private mode) */ }
    return 'en';
  },

  // Remember the English texts from the markup once, so switching is lossless.
  collect() {
    const out = { title: document.title, text: {}, html: {}, alt: {} };
    this.qsa('[data-i18n]').forEach((el) => { out.text[el.getAttribute('data-i18n')] = el.textContent; });
    this.qsa('[data-i18n-html]').forEach((el) => { out.html[el.getAttribute('data-i18n-html')] = el.innerHTML; });
    this.qsa('[data-i18n-alt]').forEach((el) => { out.alt[el.getAttribute('data-i18n-alt')] = el.getAttribute('alt') || ''; });
    out.desc = this.metaContent('description');
    out.ogTitle = this.propertyContent('og:title');
    out.ogDesc = this.propertyContent('og:description');
    this.originals = out;
    return out;
  },

  // Remember the choice (when asked to) and re-render the page.
  setLang(lang, persist) {
    this.lang = lang === 'ru' ? 'ru' : 'en';
    if (persist) {
      try {
        window.localStorage.setItem('lang', this.lang);
      } catch (e) { /* storage is optional */ }
    }
    this.apply();
    // The page script listens for this event to re-render the release line.
    document.dispatchEvent(new CustomEvent('langchange', { detail: { lang: this.lang } }));
  },

  apply() {
    const orig = this.originals || this.collect();
    const dict = this.dict.ru;
    const ru = this.lang === 'ru';

    document.documentElement.setAttribute('lang', this.lang);

    document.title = (ru && dict['meta.title']) || orig.title;
    this.setMetaContent('description', (ru && dict['meta.description']) || orig.desc);
    this.setPropertyContent('og:title', (ru && dict['meta.ogTitle']) || orig.ogTitle);
    this.setPropertyContent('og:description', (ru && dict['meta.ogDescription']) || orig.ogDesc);
    this.setPropertyContent('og:locale', ru ? 'ru_RU' : 'en_US');
    this.setPropertyContent('og:image', this.site + 'screens/main-' + this.lang + '.png');
    this.setMetaContent('twitter:image', this.site + 'screens/main-' + this.lang + '.png');

    this.qsa('[data-i18n]').forEach((el) => {
      const key = el.getAttribute('data-i18n');
      if (ru && this.hasKey(dict, key)) {
        el.textContent = dict[key];
      } else if (this.hasKey(orig.text, key)) {
        el.textContent = orig.text[key];
      }
    });
    this.qsa('[data-i18n-html]').forEach((el) => {
      const key = el.getAttribute('data-i18n-html');
      if (ru && this.hasKey(dict, key)) {
        el.innerHTML = dict[key];
      } else if (this.hasKey(orig.html, key)) {
        el.innerHTML = orig.html[key];
      }
    });
    this.qsa('[data-i18n-alt]').forEach((el) => {
      const key = el.getAttribute('data-i18n-alt');
      if (ru && this.hasKey(dict, key)) {
        el.setAttribute('alt', dict[key]);
      } else if (this.hasKey(orig.alt, key)) {
        el.setAttribute('alt', orig.alt[key]);
      }
    });
    this.qsa('[data-shot]').forEach((img) => {
      img.setAttribute('src', 'screens/' + img.getAttribute('data-shot') + '-' + this.lang + '.png');
    });
    this.qsa('.lang-btn').forEach((btn) => {
      btn.setAttribute('aria-pressed', btn.getAttribute('data-lang') === this.lang ? 'true' : 'false');
    });
  },
};
