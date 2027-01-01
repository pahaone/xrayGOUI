'use strict';

const $ = (sel) => document.querySelector(sel);

const state = {
  settings: null,
  geo: null, // geodata settings + file states (settings dialog)
  xrayUpd: null, // Xray core state: installed/latest version (xray update dialog)
  appUpd: null, // xrayGOUI update state (app update dialog)
  profiles: [],
  current: null, // profile being edited: { name, outbound (raw), spec (form view) }
  status: null,
  editMode: 'form', // 'form' | 'json' — active editor tab
  jsonDirty: false, // the JSON editor text has unsaved changes
  jsonFull: false, // the JSON tab shows the full generated config (read-only)
};

const PROTOCOLS = {
  direct: 'proto.direct',
  vless: 'VLESS',
  vmess: 'VMess',
  trojan: 'Trojan',
  shadowsocks: 'Shadowsocks',
  hysteria: 'Hysteria 2',
  amneziawg: 'AmneziaWG',
  ssh: 'SSH',
};

const SS_METHODS = ['aes-256-gcm', 'aes-128-gcm', 'chacha20-poly1305', 'aes-256-cfb', 'rc4-md5'];
const FINGERPRINTS = ['chrome', 'firefox', 'safari', 'edge', 'random'];

async function api(path, opts) {
  const res = await fetch('/api' + path, opts);
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { /* not JSON */ }
  if (!res.ok) {
    // The backend returns an error key; translate it (unknown keys pass through).
    let msg = res.status + ' ' + res.statusText;
    if (data && data.error) {
      const args = { ...(data.errorArgs || {}) };
      if (data.error === 'err.startFailed' && !args.msg) args.msg = I18N.t('err.unknown');
      msg = I18N.t(data.error, args);
    }
    throw new Error(msg);
  }
  return data;
}

const postJSON = (path, body) =>
  api(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
const putJSON = (path, body) =>
  api(path, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

function toast(msg, isError = false) {
  const el = $('#toast');
  el.textContent = msg;
  el.className = 'toast' + (isError ? ' error' : '');
  clearTimeout(toast._t);
  toast._t = setTimeout(() => el.classList.add('hidden'), isError ? 8000 : 3000);
}

function escapeHtml(s) {
  return String(s ?? '').replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
}

// profileName is the label shown for a profile in the UI: the display name
// kept from the subscription link (e.g. "🇫🇮 firstVLESS") or, for manually
// created profiles, the profile name itself. The name stays the identifier
// used in the API calls (state.current.name).
function profileName(p) {
  if (!p) return '';
  return p.displayName || p.name || '';
}

// profileLabel resolves the label of a profile known only by its name (the
// running profile reported by the status endpoint, ...).
function profileLabel(name) {
  const p = state.profiles.find((x) => x.name === name);
  return (p && p.displayName) || name;
}

function fmtDuration(sec) {
  if (sec < 60) return sec + ' ' + I18N.t('time.sec');
  if (sec < 3600) return Math.floor(sec / 60) + ' ' + I18N.t('time.min');
  return Math.floor(sec / 3600) + ' ' + I18N.t('time.hr') + ' ' +
    Math.floor((sec % 3600) / 60) + ' ' + I18N.t('time.min');
}

// ---------- status ----------

async function refreshStatus() {
  let st;
  try { st = await api('/status'); } catch { return; }
  state.status = st;
  if (st.version) {
    const vEl = $('#app-version');
    const t = 'v' + st.version;
    if (vEl.dataset.version !== t) {
      vEl.dataset.version = t;
      vEl.textContent = t;
    }
  }
  renderAppVersionBadge(st);
  renderXrayVersionBadge(st);
  const run = st.runner;
  const dot = $('#status-dot');
  const text = $('#status-text');
  if (run.running) {
    dot.className = 'dot running';
    const up = Math.floor((Date.now() - new Date(run.startedAt).getTime()) / 1000);
    text.textContent = I18N.t('status.running', { profile: profileLabel(run.profile), pid: run.pid, uptime: fmtDuration(up) });
  } else {
    dot.className = run.lastExit ? 'dot error' : 'dot';
    text.textContent = run.lastExit ? I18N.t('status.exitedWithError') : I18N.t('status.stopped');
  }
  $('#mixed-info').textContent = I18N.t('status.mixedInfo', { listen: st.mixed.listen, port: st.mixed.port });
  renderForeignWarning(st);
  $('#sysproxy').checked = st.systemProxy.enabled;
  // The Start button stays enabled when a different profile is selected,
  // so the user can switch to it with a single click.
  const switching = run.running && !!state.current && run.profile !== state.current.name;
  $('#btn-start').disabled = !state.current || (run.running && !switching);
  $('#btn-start').title = I18N.t(switching ? 'btn.start.switch.title' : 'btn.start.title');
  $('#btn-stop').disabled = !run.running;
  $('#btn-restart').disabled = !run.running;
  renderProfiles();
}

// The startup orphan scan reports foreign xray.exe processes (other
// applications) that occupy our mixed port; they are never killed, so the
// user is warned that a profile start will fail until the port is freed.
function renderForeignWarning(st) {
  const el = $('#foreign-warning');
  const list = st.foreignXray || [];
  if (!list.length) {
    el.classList.add('hidden');
    el.textContent = '';
    return;
  }
  const parts = list.map((f) => I18N.t('foreign.process', { pid: f.pid, path: f.path || '?' }));
  el.textContent = I18N.t('foreign.warning', { port: st.mixed.port, processes: parts.join('; ') });
  el.classList.remove('hidden');
}

// ---------- profiles ----------

async function loadProfiles() {
  state.profiles = await api('/profiles');
  renderProfiles();
}

function renderProfiles() {
  const ul = $('#profile-list');
  ul.innerHTML = '';
  // Two separate groups: manually created profiles and subscription profiles.
  // The API returns the profiles already sorted for display (manual ones by
  // name, subscription ones by their position in the subscription response),
  // so the lists below keep the received order.
  const manual = state.profiles.filter((p) => !p.sub);
  const fromSubs = state.profiles.filter((p) => p.sub);

  const addItem = (p) => {
    const li = document.createElement('li');
    if (state.current && state.current.name === p.name) li.classList.add('active');
    const running = state.status && state.status.runner.running &&
      state.status.runner.profile === p.name;
    const proto = p.protocol || 'direct';
    // The label is the inbound title from the subscription ("🇫🇮 firstVLESS");
    // the profile name stays the identifier used by the API.
    const label = profileName(p);
    li.innerHTML =
      `<span class="pname" title="${escapeHtml(label)}">` +
      (running ? `<span class="running-mark" title="${escapeHtml(I18N.t('side.runningMark'))}">●&nbsp;</span>` : '') +
      escapeHtml(label) +
      `</span>` +
      `<span class="badge">${escapeHtml(I18N.t(PROTOCOLS[proto] ?? proto))}</span>` +
      `<button type="button" class="pre-rename" title="${escapeHtml(I18N.t('side.rename.title'))}">✎</button>`;
    li.onclick = () => selectProfile(p.name);
    li.querySelector('.pre-rename').onclick = (e) => {
      e.stopPropagation();
      openRenameDialog(p.name);
    };
    ul.appendChild(li);
  };

  const addGroup = (titleKey, count) => {
    const li = document.createElement('li');
    li.className = 'side-group';
    li.textContent = I18N.t(titleKey) + ' (' + count + ')';
    ul.appendChild(li);
  };

  if (manual.length) {
    addGroup('side.groupManual', manual.length);
    manual.forEach(addItem);
  }
  if (fromSubs.length) {
    addGroup('side.groupSub', fromSubs.length);
    // With several subscriptions the profiles are additionally grouped by
    // the subscription that created them; a single subscription needs no
    // extra subheadings.
    const groups = [];
    const byName = new Map();
    for (const p of fromSubs) {
      const key = p.subName || '';
      if (!byName.has(key)) {
        const g = { name: key, items: [] };
        byName.set(key, g);
        groups.push(g);
      }
      byName.get(key).items.push(p);
    }
    const addSubGroup = (name, count) => {
      const li = document.createElement('li');
      li.className = 'side-subgroup';
      li.textContent = '🔗 ' + (name || '—') + ' (' + count + ')';
      ul.appendChild(li);
    };
    if (groups.length > 1) {
      for (const g of groups) {
        addSubGroup(g.name, g.items.length);
        g.items.forEach(addItem);
      }
    } else {
      fromSubs.forEach(addItem);
    }
  }
}

async function selectProfile(name) {
  try {
    state.current = await api('/profiles/' + encodeURIComponent(name));
  } catch (e) { toast(e.message, true); return; }
  state.editMode = 'form';
  state.jsonDirty = false;
  resetJsonFullView();
  renderForm();
  renderProfiles();
  refreshStatus();
}

async function createProfile(name) {
  try {
    const created = await postJSON('/profiles', {
      name,
      spec: { protocol: 'vless', network: 'tcp', security: 'none' },
    });
    $('#name-dialog').close();
    state.current = created;
    state.editMode = 'form';
    state.jsonDirty = false;
    resetJsonFullView();
    await loadProfiles();
    renderForm();
    refreshStatus();
    toast(I18N.t('toast.profileCreated', { name }));
  } catch (e) { toast(e.message, true); }
}

// ---------- renaming a profile ----------

// renameState remembers the profile whose label is being edited in the rename
// dialog (the dialog itself carries no profile data).
const renameState = { name: null };

// openRenameDialog edits the display name — the label shown in the profiles
// list and in the editor header. The profile name stays the identifier used by
// the API and by the data/profiles/<name> folder, so it is never changed here.
function openRenameDialog(name) {
  const p = state.profiles.find((x) => x.name === name);
  if (!p) return;
  renameState.name = name;
  const input = $('#rename-input');
  // An empty display name means "show the profile name": the placeholder
  // shows which name is used in that case.
  input.value = p.displayName || '';
  input.placeholder = p.name;
  $('#rename-hint').classList.toggle('hidden', !p.sub);
  $('#rename-dialog').showModal();
  input.focus();
  input.select();
}

// renameProfile saves the new label via PUT /api/profiles/{name}. An empty
// value clears the display name, so the profile name is shown again. The
// profile editor is not rebuilt (unsaved form input survives); only the
// header and the list are refreshed.
async function renameProfile() {
  const name = renameState.name;
  if (!name) return;
  try {
    const updated = await putJSON('/profiles/' + encodeURIComponent(name), {
      displayName: $('#rename-input').value.trim(),
    });
    $('#rename-dialog').close();
    renameState.name = null;
    if (state.current && state.current.name === name) {
      state.current.displayName = updated.displayName || '';
      $('#form-title').textContent = I18N.t('form.title', { name: profileName(state.current) });
    }
    await loadProfiles();
    toast(I18N.t('toast.renamed'));
  } catch (e) { toast(e.message, true); }
}

// ---------- import from a share link (clipboard) ----------

// openImportDialog shows the import dialog and tries to prefill the link
// field from the clipboard (works on localhost; the error is ignored so the
// user can still paste manually with Ctrl+V).
async function openImportDialog() {
  $('#import-link').value = '';
  $('#import-name').value = '';
  $('#import-dialog').showModal();
  try {
    const text = await navigator.clipboard.readText();
    if (text && !$('#import-link').value) $('#import-link').value = text.trim();
  } catch { /* no clipboard access — paste manually */ }
  $('#import-link').focus();
}

async function importProfile() {
  const link = $('#import-link').value.trim();
  if (!link) { toast(I18N.t('toast.needLink'), true); return; }
  try {
    const created = await postJSON('/profiles/import', {
      link,
      name: $('#import-name').value.trim(),
    });
    $('#import-dialog').close();
    state.current = created;
    state.editMode = 'form';
    state.jsonDirty = false;
    resetJsonFullView();
    await loadProfiles();
    renderForm();
    refreshStatus();
    toast(I18N.t('toast.profileCreated', { name: profileName(created) }));
  } catch (e) { toast(e.message, true); }
}

// ---------- subscriptions ----------

const subsState = { list: [], editingId: null };

async function openSubsDialog() {
  resetSubForm();
  $('#subs-dialog').showModal();
  await loadSubscriptions();
}

async function loadSubscriptions() {
  try { subsState.list = await api('/subscriptions'); }
  catch (e) { toast(e.message, true); return; }
  renderSubscriptions();
}

function renderSubscriptions() {
  const ul = $('#subs-list');
  ul.innerHTML = '';
  for (const sub of subsState.list) {
    const li = document.createElement('li');
    const lu = sub.lastUpdate;
    let status;
    if (!lu) status = I18N.t('subs.never');
    else if (!lu.ok) status = I18N.t('subs.errorStatus', { msg: lu.error });
    else status = I18N.t('subs.updatedAt', { time: new Date(lu.at).toLocaleString() }) +
      ' · ' + I18N.t('subs.profilesCount', { count: sub.profiles ?? 0 });
    li.innerHTML =
      `<div class="row"><b>${escapeHtml(sub.name)}</b>` +
      (sub.enabled ? '' : ` <span class="badge">${escapeHtml(I18N.t('subs.disabled'))}</span>`) +
      `<span class="spacer"></span>` +
      `<button class="btn small" data-act="sync" title="${escapeHtml(I18N.t('subs.update'))}">⟳</button>` +
      `<button class="btn small" data-act="edit" title="${escapeHtml(I18N.t('subs.edit'))}">✎</button>` +
      `<button class="btn small danger" data-act="del" title="${escapeHtml(I18N.t('subs.delete'))}">🗑</button></div>` +
      `<div class="url" title="${escapeHtml(sub.url)}">${escapeHtml(sub.url)}</div>` +
      `<div class="status${lu && !lu.ok ? ' error' : ''}">${escapeHtml(status)}</div>`;
    li.querySelector('[data-act="sync"]').onclick = () => syncSubscription(sub.id);
    li.querySelector('[data-act="edit"]').onclick = () => editSubscription(sub);
    li.querySelector('[data-act="del"]').onclick = () => deleteSubscription(sub.id);
    ul.appendChild(li);
  }
}

function resetSubForm() {
  subsState.editingId = null;
  $('#sub-url').value = '';
  $('#sub-name').value = '';
  $('#sub-interval').value = 24;
  $('#sub-ua').value = '';
  $('#sub-enabled').checked = true;
  $('#btn-subs-ok').textContent = I18N.t('subs.add');
}

function editSubscription(sub) {
  subsState.editingId = sub.id;
  $('#sub-url').value = sub.url;
  $('#sub-name').value = sub.name;
  $('#sub-interval').value = sub.intervalHours;
  $('#sub-ua').value = sub.userAgent ?? '';
  $('#sub-enabled').checked = !!sub.enabled;
  $('#btn-subs-ok').textContent = I18N.t('subs.save');
}

function toastSubResult(sub) {
  const lu = sub && sub.lastUpdate;
  if (lu && !lu.ok) toast(I18N.t('toast.subUpdateFailed', { msg: lu.error }), true);
  else toast(I18N.t('toast.subUpdated', { count: lu ? lu.count : 0 }));
}

async function saveSubscription() {
  const url = $('#sub-url').value.trim();
  if (!url) { toast(I18N.t('toast.needSubUrl'), true); return; }
  const body = {
    url,
    name: $('#sub-name').value.trim(),
    intervalHours: Number($('#sub-interval').value) || 24,
    userAgent: $('#sub-ua').value.trim(),
    enabled: $('#sub-enabled').checked,
  };
  try {
    const sub = subsState.editingId
      ? await putJSON('/subscriptions/' + encodeURIComponent(subsState.editingId), body)
      : await postJSON('/subscriptions', body);
    resetSubForm();
    toastSubResult(sub);
    await loadSubscriptions();
    await loadProfiles();
    refreshStatus();
  } catch (e) { toast(e.message, true); }
}

async function syncSubscription(id) {
  try {
    const sub = await postJSON('/subscriptions/' + encodeURIComponent(id) + '/update', {});
    toastSubResult(sub);
    await loadSubscriptions();
    await loadProfiles();
  } catch (e) { toast(e.message, true); }
}

async function deleteSubscription(id) {
  if (!confirm(I18N.t('confirm.deleteSub'))) return;
  try {
    await api('/subscriptions/' + encodeURIComponent(id) + '?deleteProfiles=1', { method: 'DELETE' });
    if (subsState.editingId === id) resetSubForm();
    toast(I18N.t('toast.subDeleted'));
    await loadSubscriptions();
    await loadProfiles();
    refreshStatus();
  } catch (e) { toast(e.message, true); }
}

// checkExtraJson validates the xhttp extra JSON field before saving.
function checkExtraJson() {
  const o = state.current.spec;
  if (!o.xhttpExtra) return true;
  try { JSON.parse(o.xhttpExtra); return true; }
  catch { toast(I18N.t('toast.badXhttpExtra'), true); return false; }
}

// buildSavePayload collects the active tab into a PUT body. Returns null when
// the input is invalid (an error toast is shown in that case). The routing
// rules are global and saved separately via /api/routing.
function buildSavePayload() {
  // The full config view is read-only; saving it would corrupt the outbound.
  if (state.jsonFull) {
    toast(I18N.t('toast.fullConfigViewOnly'), true);
    return null;
  }
  let payload;
  if (state.editMode === 'json') {
    const text = $('#json-editor').value.trim();
    let ob = null;
    if (text) {
      try { ob = JSON.parse(text); }
      catch { toast(I18N.t('toast.badOutboundJson'), true); return null; }
      if (typeof ob !== 'object' || Array.isArray(ob)) {
        toast(I18N.t('toast.badOutboundJson'), true); return null;
      }
    }
    // An empty editor means "direct": send {} instead of null.
    payload = { outbound: ob ?? {} };
  } else {
    collectForm();
    const o = state.current.spec;
    if (o.protocol !== 'direct') {
      if (!o.address) { toast(I18N.t('toast.needAddress'), true); return null; }
      if (!o.port) { toast(I18N.t('toast.needPort'), true); return null; }
    }
    if (!checkExtraJson()) return null;
    payload = { spec: o };
  }
  return payload;
}

async function saveProfile() {
  if (!state.current) return;
  const body = buildSavePayload();
  if (!body) return;
  try {
    state.current = await putJSON('/profiles/' + encodeURIComponent(state.current.name), body);
    state.jsonDirty = false;
    toast(I18N.t('toast.saved'));
    await loadProfiles();
  } catch (e) { toast(e.message, true); }
}

// ---------- editor tabs (form / raw JSON) ----------

function setEditMode(mode) {
  state.editMode = mode;
  document.querySelectorAll('#editor-tabs .tab').forEach((b) =>
    b.classList.toggle('active', b.dataset.tab === mode));
  $('#form-fields').classList.toggle('hidden', mode !== 'form');
  $('#json-block').classList.toggle('hidden', mode !== 'json');
  $('#stats-block').classList.toggle('hidden', mode !== 'stats');
  if (mode === 'stats') refreshProfileStats();
  if (mode === 'json') refreshJsonHighlight();
}

// switchTab moves between the form and the raw JSON tabs. The pair is kept in
// sync via the backend /profiles/convert endpoint.
async function switchTab(mode) {
  if (!state.current || mode === state.editMode) return;
  // The stats tab reads the live counters from the backend; the form and the
  // JSON editor keep their state while it is hidden, so no conversion is
  // needed when entering or leaving it.
  if (mode === 'stats') { setEditMode('stats'); return; }
  if (mode === 'json') {
    // Keep the read-only full config view as it is when re-entering the tab.
    if (state.jsonFull) { setEditMode('json'); return; }
    collectForm();
    try {
      const res = await postJSON('/profiles/convert', {
        spec: state.current.spec,
        base: state.current.outbound,
      });
      state.current.outbound = res.outbound ?? null;
      $('#json-editor').value = state.current.outbound
        ? JSON.stringify(state.current.outbound, null, 2) : '';
      state.jsonDirty = false;
      setEditMode('json');
    } catch (e) { toast(e.message, true); }
    return;
  }
  // -> form
  // Leaving the JSON tab ends the read-only full config view first, so the
  // save button is re-enabled and the parse below sees the cached outbound.
  if (state.jsonFull) await setJsonFullView(false);
  if (state.editMode !== 'json') { setEditMode('form'); return; }
  if (state.jsonDirty && !confirm(I18N.t('confirm.discardJson'))) return;
  const text = $('#json-editor').value.trim();
  let ob = null;
  if (text) {
    try { ob = JSON.parse(text); }
    catch { toast(I18N.t('toast.badOutboundJson'), true); return; }
    if (typeof ob !== 'object' || Array.isArray(ob)) {
      toast(I18N.t('toast.badOutboundJson'), true); return;
    }
  }
  try {
    const res = await postJSON('/profiles/convert', { outbound: ob ?? {} });
    state.current.spec = res.spec;
    state.current.outbound = ob;
    state.jsonDirty = false;
    renderForm();
    setEditMode('form');
  } catch (e) { toast(e.message, true); }
}

// ---------- full config view (JSON tab) ----------

// jsonOutboundText caches the editable outbound JSON while the read-only
// full config view is on, so turning it off restores the text as-is.
let jsonOutboundText = null;

// setJsonFullView switches the JSON tab between the editable outbound object
// and the read-only generated config.json (the complete Xray configuration).
async function setJsonFullView(on) {
  const ta = $('#json-editor');
  if (on) {
    if (!state.current) return;
    let data;
    try {
      data = await api('/profiles/' + encodeURIComponent(state.current.name) + '/fullconfig');
    } catch (e) {
      toast(e.message, true);
      $('#json-full-view').checked = false;
      return;
    }
    jsonOutboundText = ta.value;
    ta.value = data ? JSON.stringify(data, null, 2) : '';
    state.jsonDirty = false;
    ta.readOnly = true;
    $('#btn-json-format').disabled = true;
    $('#btn-save').disabled = true;
  } else {
    if (jsonOutboundText !== null) ta.value = jsonOutboundText;
    jsonOutboundText = null;
    ta.readOnly = false;
    $('#btn-json-format').disabled = false;
    $('#btn-save').disabled = false;
  }
  state.jsonFull = on;
  refreshJsonHighlight();
}

// resetJsonFullView silently leaves the full config view (profile switched,
// created or imported); the caller has already reset the editor state.
function resetJsonFullView() {
  if (!state.jsonFull) return;
  $('#json-full-view').checked = false;
  const ta = $('#json-editor');
  if (jsonOutboundText !== null) ta.value = jsonOutboundText;
  jsonOutboundText = null;
  ta.readOnly = false;
  $('#btn-json-format').disabled = false;
  $('#btn-save').disabled = false;
  state.jsonFull = false;
}

// formatJson pretty-prints the JSON editor content.
function formatJson() {
  try {
    const ob = JSON.parse($('#json-editor').value);
    $('#json-editor').value = JSON.stringify(ob, null, 2);
    state.jsonDirty = true;
    refreshJsonHighlight();
  } catch { toast(I18N.t('toast.badOutboundJson'), true); }
}

// ---------- JSON syntax highlighting (raw JSON tab) ----------

// jsonTokenRe matches a single JSON token: a string (optionally followed by
// the colon that turns it into an object key), a number, or a literal.
// An unterminated quote does not span newlines, so malformed JSON is still
// highlighted line by line.
const jsonTokenRe =
  /("(?:[^"\\\r\n]|\\.)*")(\s*:)?|(-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?)|\b(true|false|null)\b/g;

// highlightJson renders JSON text as HTML with colored tokens. Invalid JSON
// gets highlighted as far as possible; the rest is shown as plain text.
function highlightJson(text) {
  let html = '';
  let last = 0;
  jsonTokenRe.lastIndex = 0;
  let m;
  while ((m = jsonTokenRe.exec(text)) !== null) {
    html += escapeHtml(text.slice(last, m.index));
    if (m[1] !== undefined) {
      html += '<span class="' + (m[2] !== undefined ? 'tk-key' : 'tk-str') + '">' +
        escapeHtml(m[1]) + '</span>';
      if (m[2] !== undefined) html += escapeHtml(m[2]); // the colon after a key
    } else if (m[3] !== undefined) {
      html += '<span class="tk-num">' + escapeHtml(m[3]) + '</span>';
    } else {
      html += '<span class="tk-lit">' + escapeHtml(m[4]) + '</span>';
    }
    last = m.index + m[0].length;
  }
  // The extra newline keeps the overlay height in sync when the text ends
  // with a line break (browsers drop a trailing newline in <pre>).
  return html + escapeHtml(text.slice(last)) + '\n';
}

// refreshJsonHighlight re-renders the overlay layer from the textarea value.
function refreshJsonHighlight() {
  $('#json-highlight').innerHTML = highlightJson($('#json-editor').value);
  syncJsonHighlight();
}

// syncJsonHighlight copies the textarea scroll position to the overlay.
function syncJsonHighlight() {
  const ta = $('#json-editor');
  const pre = $('#json-highlight');
  pre.scrollTop = ta.scrollTop;
  pre.scrollLeft = ta.scrollLeft;
}

// ---------- profile statistics (Xray traffic counters) ----------

// fmtBytes renders a byte count with a binary unit suffix.
function fmtBytes(n) {
  n = Number(n) || 0;
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return (i === 0 ? n : n.toFixed(1)) + ' ' + units[i];
}

// statsTagLabel localizes the well-known Xray counter tags (the outbound
// tags generated by the app); unknown tags are shown as-is.
function statsTagLabel(tag) {
  const keys = { proxy: 'stats.tag.proxy', direct: 'stats.tag.direct', block: 'stats.tag.block', mixed: 'stats.tag.mixed' };
  const key = keys[tag];
  return key ? I18N.t(key) : tag;
}

// renderStatsTable renders one counter group (inbound / outbound / user) as
// a table with per-row and total uplink/downlink/sum columns.
function renderStatsTable(titleKey, rows) {
  if (!rows || !rows.length) return '';
  let sumUp = 0, sumDown = 0;
  const body = rows.map((r) => {
    sumUp += Number(r.uplink) || 0;
    sumDown += Number(r.downlink) || 0;
    return `<tr><td>${escapeHtml(statsTagLabel(r.tag))}</td>` +
      `<td class="num">↑ ${escapeHtml(fmtBytes(r.uplink))}</td>` +
      `<td class="num">↓ ${escapeHtml(fmtBytes(r.downlink))}</td>` +
      `<td class="num">${escapeHtml(fmtBytes((Number(r.uplink) || 0) + (Number(r.downlink) || 0)))}</td></tr>`;
  }).join('');
  return `<table class="stats-table">
    <thead><tr><th colspan="4">${escapeHtml(I18N.t(titleKey))}</th></tr>
    <tr><th>${escapeHtml(I18N.t('stats.column'))}</th><th class="num">↑ ${escapeHtml(I18N.t('stats.up'))}</th><th class="num">↓ ${escapeHtml(I18N.t('stats.down'))}</th><th class="num">${escapeHtml(I18N.t('stats.total'))}</th></tr></thead>
    <tbody>${body}
    <tr class="stats-total"><td>${escapeHtml(I18N.t('stats.total'))}</td><td class="num">↑ ${escapeHtml(fmtBytes(sumUp))}</td><td class="num">↓ ${escapeHtml(fmtBytes(sumDown))}</td><td class="num">${escapeHtml(fmtBytes(sumUp + sumDown))}</td></tr>
    </tbody></table>`;
}

// refreshProfileStats loads and renders the statistics of the selected profile.
async function refreshProfileStats() {
  if (!state.current) return;
  const name = state.current.name;
  const box = $('#stats-body');
  const status = $('#stats-status');
  try {
    const res = await api('/profiles/' + encodeURIComponent(name) + '/stats');
    if (!state.current || state.current.name !== name || state.editMode !== 'stats') return;
    const hasData = (res.inbound?.length || res.outbound?.length || res.users?.length);
    if (res.running) {
      status.textContent = I18N.t('stats.running', { time: new Date(res.updatedAt).toLocaleTimeString() });
    } else if (res.stale && hasData) {
      status.textContent = I18N.t('stats.stale', { time: new Date(res.updatedAt).toLocaleString() });
    } else {
      status.textContent = I18N.t('stats.empty');
    }
    const tables = renderStatsTable('stats.inbound', res.inbound) +
      renderStatsTable('stats.outbound', res.outbound) +
      renderStatsTable('stats.users', res.users);
    box.innerHTML =
      (res.check ? renderLastCheck(res.check) : '') +
      (tables || (hasData ? '' : `<div class="muted">${escapeHtml(I18N.t('stats.noCounters'))}</div>`));
    refreshSpeedtest();
  } catch (e) {
    status.textContent = '';
    box.innerHTML = `<div class="bad">${escapeHtml(I18N.t('stats.error', { msg: e.message }))}</div>`;
  }
}

async function deleteProfile() {
  if (!state.current) return;
  if (!confirm(I18N.t('confirm.deleteProfile', { name: profileName(state.current) }))) return;
  try {
    await api('/profiles/' + encodeURIComponent(state.current.name), { method: 'DELETE' });
    state.current = null;
    $('#profile-form').classList.add('hidden');
    $('#editor-empty').classList.remove('hidden');
    toast(I18N.t('toast.profileDeleted'));
    await loadProfiles();
    refreshStatus();
  } catch (e) { toast(e.message, true); }
}
// ---------- profile form ----------

function textField(key, label, attrs = '') {
  const v = escapeHtml(state.current.spec[key] ?? '');
  return `<label>${escapeHtml(label)}<input type="text" data-key="${key}" value="${v}" ${attrs}></label>`;
}

function numberField(key, label, attrs = '') {
  const v = state.current.spec[key] ?? '';
  return `<label>${escapeHtml(label)}<input type="number" data-key="${key}" value="${v}" min="1" max="65535" ${attrs}></label>`;
}

function textareaField(key, label, rows = 3) {
  const v = escapeHtml(state.current.spec[key] ?? '');
  return `<label>${escapeHtml(label)}<textarea data-key="${key}" rows="${rows}" spellcheck="false">${v}</textarea></label>`;
}

function selectField(key, label, options) {
  const cur = state.current.spec[key] ?? '';
  const opts = options.map(([v, t]) =>
    `<option value="${escapeHtml(v)}"${v === cur ? ' selected' : ''}>${escapeHtml(t)}</option>`).join('');
  return `<label>${escapeHtml(label)}<select data-key="${key}">${opts}</select></label>`;
}

function renderForm() {
  $('#editor-empty').classList.add('hidden');
  $('#profile-form').classList.remove('hidden');
  $('#form-title').textContent = I18N.t('form.title', { name: profileName(state.current) });
  $('#btn-delete').classList.remove('hidden');
  $('#test-result').classList.add('hidden');

  const protoOpts = Object.entries(PROTOCOLS)
    .map(([v, k]) => `<option value="${v}">${escapeHtml(I18N.t(k))}</option>`).join('');

  $('#form-fields').innerHTML = `
    <fieldset>
      <legend>${escapeHtml(I18N.t('legend.server'))}</legend>
      <div class="grid2">
        <label>${escapeHtml(I18N.t('field.protocol'))}<select id="f-protocol">${protoOpts}</select></label>
        <div id="server-fields" class="grid2 wide"></div>
      </div>
    </fieldset>
    <div id="transport-block">
      <fieldset>
        <legend>${escapeHtml(I18N.t('legend.transport'))}</legend>
        <div class="grid2">
          <label>${escapeHtml(I18N.t('field.network'))}<select id="f-network">
            <option value="tcp">TCP</option>
            <option value="ws">WebSocket</option>
            <option value="grpc">gRPC</option>
            <option value="xhttp">XHTTP</option>
            <option value="hysteria">Hysteria (QUIC)</option>
          </select></label>
          <div id="net-fields" class="grid2 wide"></div>
        </div>
      </fieldset>
    </div>
    <div id="security-block">
      <fieldset>
        <legend>${escapeHtml(I18N.t('legend.security'))}</legend>
        <div class="grid2">
          <label>${escapeHtml(I18N.t('field.security'))}<select id="f-security">
            <option value="none">${escapeHtml(I18N.t('sec.none'))}</option>
            <option value="tls">${escapeHtml(I18N.t('sec.tls'))}</option>
            <option value="reality">${escapeHtml(I18N.t('sec.reality'))}</option>
          </select></label>
          <div id="sec-fields" class="grid2 wide"></div>
        </div>
      </fieldset>
    </div>
    <div id="awg-block" class="hidden">
      <fieldset>
        <legend>${escapeHtml(I18N.t('legend.awgObfs'))}</legend>
        <div id="awg-fields" class="grid2"></div>
      </fieldset>
    </div>`;

  $('#f-protocol').value = state.current.spec.protocol || 'direct';
  $('#f-network').value = state.current.spec.network || 'tcp';
  $('#f-security').value = state.current.spec.security || 'none';
  renderSubFields();

  $('#f-protocol').onchange = renderSubFields;
  $('#f-network').onchange = renderSubFields;
  $('#f-security').onchange = renderSubFields;
  setEditMode(state.editMode);
}

// collectForm saves the entered values into state.current.spec.
function collectForm() {
  if (!state.current) return;
  const o = state.current.spec;
  o.protocol = $('#f-protocol').value;
  o.network = $('#f-network').value;
  o.security = $('#f-security').value;
  // Hysteria2 has a fixed transport (hysteria over QUIC) and TLS.
  if (o.protocol === 'hysteria') {
    o.network = 'hysteria';
    o.security = 'tls';
  }
  // AmneziaWG and SSH are tunnels handled by the app itself (no Xray
  // transport): the generated config chains through the local SOCKS5 port of
  // the in-process engine.
  if (o.protocol === 'amneziawg' || o.protocol === 'ssh') {
    o.network = 'raw';
    o.security = 'none';
  }
  document.querySelectorAll('#form-fields [data-key]').forEach((el) => {
    const k = el.dataset.key;
    if (el.type === 'number') o[k] = el.value ? Number(el.value) : 0;
    else o[k] = el.value;
  });
}

function renderSubFields() {
  collectForm();
  const proto = $('#f-protocol').value;
  let net = $('#f-network').value;
  let sec = $('#f-security').value;

  // Hysteria2: the transport and security are fixed (hysteria + TLS), the
  // selects are locked; leaving the protocol resets the network to TCP.
  const hy2 = proto === 'hysteria';
  const awg = proto === 'amneziawg';
  const ssh = proto === 'ssh';
  // Tun = protocols served by an in-process tunnel engine (no Xray transport).
  const tun = awg || ssh;
  if (hy2) {
    net = 'hysteria';
    sec = 'tls';
    $('#f-network').value = net;
    $('#f-security').value = sec;
  } else if (net === 'hysteria') {
    net = 'tcp';
    $('#f-network').value = net;
  }
  $('#f-network').disabled = hy2 || tun;
  $('#f-security').disabled = hy2 || tun;

  const sf = [];
  if (proto !== 'direct') {
    sf.push(textField('address', I18N.t('field.address'), 'placeholder="example.com"'));
    sf.push(numberField('port', I18N.t('field.port'), ssh ? 'placeholder="22"' : ''));
    if (proto === 'vless' || proto === 'vmess') sf.push(textField('id', I18N.t('field.userId')));
    if (proto === 'vless') {
      sf.push(selectField('flow', 'flow', [['', I18N.t('option.none')], ['xtls-rprx-vision', 'xtls-rprx-vision']]));
    }
    if (proto === 'trojan') sf.push(textField('password', I18N.t('field.password')));
    if (proto === 'hysteria') sf.push(textField('password', I18N.t('field.hy2Auth')));
    if (proto === 'shadowsocks') {
      sf.push(selectField('method', I18N.t('field.ssMethod'), SS_METHODS.map((m) => [m, m])));
      sf.push(textField('password', I18N.t('field.ssPassword')));
    }
    if (awg) {
      // AmneziaWG: interface/peer keys and the tunnel parameters.
      sf.push(textField('awgPrivateKey', I18N.t('field.awgPrivateKey'), 'placeholder="base64"'));
      sf.push(textField('awgPublicKey', I18N.t('field.awgPublicKey'), 'placeholder="base64"'));
      sf.push(textField('awgPresharedKey', I18N.t('field.awgPresharedKey'), 'placeholder="base64"'));
      sf.push(textField('awgAddress', I18N.t('field.awgAddress'), 'placeholder="10.8.1.2/32"'));
      sf.push(textField('awgDns', I18N.t('field.awgDns'), 'placeholder="1.1.1.1"'));
      sf.push(numberField('awgMtu', 'MTU', 'placeholder="1420"'));
      sf.push(textField('awgAllowedIps', 'AllowedIPs', 'placeholder="0.0.0.0/0, ::/0"'));
      sf.push(textField('awgKeepalive', 'PersistentKeepalive', 'placeholder="25"'));
    }
    if (ssh) {
      // SSH tunnel: the credentials and the optional host key pin. A private
      // key is an alternative to the password (its passphrase is optional).
      sf.push(textField('sshUser', I18N.t('field.sshUser')));
      sf.push(textField('sshPassword', I18N.t('field.sshPassword')));
      sf.push(textareaField('sshPrivateKey', I18N.t('field.sshPrivateKey'), 5));
      sf.push(textField('sshPrivateKeyPassphrase', I18N.t('field.sshPrivateKeyPassphrase')));
      sf.push(textField('sshHostKey', I18N.t('field.sshHostKey'), 'placeholder="SHA256:…"'));
    }
  }
  $('#server-fields').innerHTML = sf.join('');

  $('#transport-block').classList.toggle('hidden', proto === 'direct' || tun);
  $('#security-block').classList.toggle('hidden', proto === 'direct' || tun);
  $('#awg-block').classList.toggle('hidden', !awg);
  if (awg) renderAwgObfs();

  const nf = [];
  if (net === 'ws') {
    nf.push(textField('wsPath', I18N.t('field.wsPath'), 'placeholder="/path"'));
    nf.push(textField('wsHost', I18N.t('field.wsHost')));
  }
  if (net === 'grpc') nf.push(textField('grpcServiceName', I18N.t('field.grpcService')));
  if (net === 'xhttp') {
    nf.push(textField('xhttpPath', I18N.t('field.xhttpPath'), 'placeholder="/path"'));
    nf.push(textField('xhttpHost', I18N.t('field.xhttpHost')));
    nf.push(selectField('xhttpMode', I18N.t('field.xhttpMode'), [['', I18N.t('option.none')], ['auto', 'auto'], ['packet-up', 'packet-up'], ['stream-up', 'stream-up'], ['stream-one', 'stream-one']]));
    nf.push(textareaField('xhttpExtra', I18N.t('field.xhttpExtra')));
  }
  if (net === 'hysteria') {
    // Hysteria2 FinalMask fields: Salamander obfuscation (obfs) and udphop
    // port hopping (mport). udphop maps onto the finalmask.udp chain.
    nf.push(textField('obfsPassword', I18N.t('field.obfsPassword')));
    nf.push(textField('udphopPorts', I18N.t('field.udphopPorts'), 'placeholder="1236-1379"'));
    nf.push(textField('udphopInterval', I18N.t('field.udphopInterval'), 'placeholder="30-60"'));
    // QUIC congestion control (finalmask.quicParams). The brutal rate limits
    // are only shown for the brutal modes and are mandatory for "brutal"
    // (both) and "force-brutal" (upload only).
    nf.push(selectField('congestion', I18N.t('field.hy2Congestion'), [
      ['', I18N.t('option.default')],
      ['brutal', 'brutal'],
      ['reno', 'reno'],
      ['bbr', 'bbr'],
      ['force-brutal', 'force-brutal'],
    ]));
    const cg = state.current.spec.congestion || '';
    // An empty congestion means "brutal" in Hysteria2, so the rate limits
    // are shown for it too when a profile already carries them.
    const brutal = cg === 'brutal' || cg === 'force-brutal' ||
      (cg === '' && (state.current.spec.brutalUp || state.current.spec.brutalDown));
    if (brutal) {
      nf.push(textField('brutalUp', I18N.t('field.brutalUp'), 'placeholder="20 mb"'));
      nf.push(textField('brutalDown', I18N.t('field.brutalDown'), 'placeholder="100 mbps"'));
    } else if (cg === 'reno' || cg === 'bbr') {
      // The rate limits are only meaningful for the brutal modes; drop them
      // from the spec so they are not sent/stored for reno/bbr.
      delete state.current.spec.brutalUp;
      delete state.current.spec.brutalDown;
    }
  }
  $('#net-fields').innerHTML = nf.join('');
  const cgSel = $('#net-fields [data-key="congestion"]');
  if (cgSel) cgSel.onchange = () => renderSubFields();

  const fpOpts = [['', I18N.t('option.none')], ...FINGERPRINTS.map((f) => [f, f])];
  const kf = [];
  if (sec === 'tls') {
    kf.push(textField('serverName', I18N.t('field.serverName')));
    kf.push(selectField('fingerprint', I18N.t('field.fingerprint'), fpOpts));
    // "allowInsecure" was removed from Xray-core 26.x; certificate pinning
    // (pinnedPeerCertSha256) is its replacement.
    kf.push(textField('pinnedPeerCertSha256', I18N.t('field.pinnedPeerCertSha256'), 'placeholder="SHA256 (hex)"'));
    // ECH is only supported by Xray for TLS security (tlsSettings); the
    // REALITY and "none" security sections do not render this field.
    kf.push(textareaField('echConfigList', I18N.t('field.echConfigList')));
  }
  if (sec === 'reality') {
    kf.push(textField('serverName', I18N.t('field.serverNamesReality')));
    kf.push(textField('publicKey', I18N.t('field.publicKey')));
    kf.push(textField('shortId', I18N.t('field.shortId')));
    kf.push(selectField('fingerprint', I18N.t('field.fingerprint'), fpOpts));
  }
  $('#sec-fields').innerHTML = kf.join('');
}

// renderAwgObfs fills the AmneziaWG obfuscation section (Jc/Jmin/Jmax,
// S1–S4, H1–H4, the AWG 3.1 CPS chains I1–I5, HeaderProtectionKey and the
// timing/toggle parameters). Empty fields fall back to the engine defaults.
function renderAwgObfs() {
  const af = [];
  for (const k of ['awgJc', 'awgJmin', 'awgJmax', 'awgS1', 'awgS2', 'awgS3', 'awgS4',
    'awgH1', 'awgH2', 'awgH3', 'awgH4']) {
    af.push(textField(k, k.replace(/^awg/, '')));
  }
  af.push(textareaField('awgI1', 'I1 (CPS)'));
  for (const k of ['awgI2', 'awgI3', 'awgI4', 'awgI5']) {
    af.push(textField(k, k.replace(/^awg/, '') + ' (CPS)'));
  }
  af.push(textareaField('awgHeaderProtectionKey', 'HeaderProtectionKey'));
  af.push(textField('awgContentPadding', 'ContentPaddingAddition', 'placeholder="8-46"'));
  af.push(textField('awgRekeyAfterTime', 'RekeyAfterTime'));
  af.push(textField('awgRekeyTimeout', 'RekeyTimeout'));
  af.push(textField('awgRejectAfterTime', 'RejectAfterTime'));
  af.push(textField('awgKeepaliveTimeout', 'KeepaliveTimeout'));
  af.push(textField('awgMaxHandshakeAttempts', 'MaxHandshakeAttempts'));
  af.push(selectField('awgRandomTrailers', 'RandomTrailers',
    [['', I18N.t('option.default')], ['on', 'on'], ['off', 'off']]));
  af.push(selectField('awgDisableCookies', 'DisableCookies',
    [['', I18N.t('option.default')], ['on', 'on'], ['off', 'off']]));
  $('#awg-fields').innerHTML = af.join('');
}

// ---------- routing (маршрутизация, общие правила для всех профилей) ----------

const ROUTING_ACTIONS = [
  ['block', 'routing.action.block'],
  ['direct', 'routing.action.direct'],
  ['proxy', 'routing.action.proxy'],
];

// routingState holds the global routing spec being edited in the dialog;
// it is loaded from /api/routing when the dialog opens.
let routingState = null;

// ensureRouting guarantees the routing spec exists while the dialog is open.
function ensureRouting() {
  if (!routingState) {
    routingState = { domainStrategy: 'AsIs', rules: [] };
  }
  return routingState;
}

// openRoutingDialog loads the global routing spec and shows the dialog.
async function openRoutingDialog() {
  try {
    routingState = await api('/routing');
  } catch (e) { toast(e.message, true); return; }
  renderRouting();
  $('#routing-dialog').showModal();
}

// saveRouting persists the global routing spec; the backend regenerates the
// profiles' configs and restarts Xray if it is running.
async function saveRouting() {
  try {
    routingState = await putJSON('/routing', collectRouting());
    $('#routing-dialog').close();
    toast(I18N.t('toast.settingsSaved'));
    refreshStatus();
  } catch (e) { toast(e.message, true); }
}

// splitList parses a comma-separated input into a trimmed list of values.
const splitList = (s) => s.split(',').map((x) => x.trim()).filter(Boolean);

function renderRouting() {
  if (!routingState) return;
  $('#routing-domain-strategy').value = routingState.domainStrategy || 'AsIs';
  const box = $('#routing-rules');
  box.innerHTML = '';
  routingState.rules.forEach((rule, i) => box.appendChild(renderRuleCard(rule, i)));
  $('#routing-empty').classList.toggle('hidden', routingState.rules.length > 0);
}

function renderRuleCard(rule, index) {
  const spec = ensureRouting();
  const card = document.createElement('div');
  card.className = 'rule-card' + (rule.enabled ? '' : ' disabled');
  const list = (a) => escapeHtml((a ?? []).join(', '));
  // Built-in preset rules are recognized by their remark prefix; they are
  // marked with a badge but edited/deleted like ordinary rules.
  const isPreset = String(rule.remark ?? '').startsWith('preset-');
  const actionOpts = ROUTING_ACTIONS.map(([v, key]) =>
    `<option value="${v}"${v === rule.action ? ' selected' : ''}>${escapeHtml(I18N.t(key))}</option>`).join('');
  const net = rule.network ?? '';
  const netOpts = ['', 'tcp', 'udp', 'tcp,udp'].map((v) =>
    `<option value="${v}"${v === net ? ' selected' : ''}>${v === '' ? escapeHtml(I18N.t('routing.networkAny')) : v}</option>`).join('');
  card.innerHTML = `
    <div class="rule-head">
      <label class="checkbox rule-enabled" title="${escapeHtml(I18N.t('routing.enabled.title'))}">
        <input type="checkbox" data-field="enabled"${rule.enabled ? ' checked' : ''}>
      </label>
      <span class="rule-num">#${index + 1}</span>
      ${isPreset ? `<span class="preset-badge" title="${escapeHtml(I18N.t('routing.presetBadge.title'))}">${escapeHtml(I18N.t('routing.presetBadge'))}</span>` : ''}
      <select data-field="action" title="${escapeHtml(I18N.t('routing.action.title'))}">${actionOpts}</select>
      <input type="text" class="rule-remark" data-field="remark" value="${escapeHtml(rule.remark ?? '')}"
             placeholder="${escapeHtml(I18N.t('routing.remark.placeholder'))}">
      <span class="spacer"></span>
      <button type="button" class="btn small" data-act="up" title="${escapeHtml(I18N.t('routing.moveUp'))}"${index === 0 ? ' disabled' : ''}>↑</button>
      <button type="button" class="btn small" data-act="down" title="${escapeHtml(I18N.t('routing.moveDown'))}"${index === spec.rules.length - 1 ? ' disabled' : ''}>↓</button>
      <button type="button" class="btn small danger" data-act="del" title="${escapeHtml(I18N.t('routing.delete'))}">🗑</button>
    </div>
    <div class="grid2">
      <label>${escapeHtml(I18N.t('routing.domain'))}<input type="text" data-field="domain" value="${list(rule.domain)}" placeholder="example.com, site.org"></label>
      <label>${escapeHtml(I18N.t('routing.full'))}<input type="text" data-field="full" value="${list(rule.full)}" placeholder="exact.example.com"></label>
      <label>${escapeHtml(I18N.t('routing.geosite'))}<input type="text" data-field="geosite" value="${list(rule.geosite)}" placeholder="cn, category-ads-all"></label>
      <label>${escapeHtml(I18N.t('routing.geoip'))}<input type="text" data-field="geoip" value="${list(rule.geoip)}" placeholder="ru, private"></label>
      <label>${escapeHtml(I18N.t('routing.ip'))}<input type="text" data-field="ip" value="${list(rule.ip)}" placeholder="192.168.0.0/16, 10.0.0.1"></label>
      <label>${escapeHtml(I18N.t('routing.port'))}<input type="text" data-field="port" value="${escapeHtml(rule.port ?? '')}" placeholder="443, 80, 1000-2000"></label>
      <label>${escapeHtml(I18N.t('routing.protocol'))}<input type="text" data-field="protocol" value="${list(rule.protocol)}" placeholder="http, tls, bittorrent"></label>
      <label>${escapeHtml(I18N.t('routing.network'))}<select data-field="network">${netOpts}</select></label>
    </div>`;

  card.querySelectorAll('[data-field]').forEach((el) => {
    const apply = () => {
      const f = el.dataset.field;
      if (f === 'enabled') {
        rule.enabled = el.checked;
        card.classList.toggle('disabled', !el.checked);
      } else if (['domain', 'full', 'geosite', 'geoip', 'ip', 'protocol'].includes(f)) {
        rule[f] = splitList(el.value);
      } else {
        rule[f] = el.value.trim();
      }
    };
    el.oninput = apply;
    el.onchange = apply;
  });
  card.querySelector('[data-act="del"]').onclick = () => {
    spec.rules.splice(index, 1);
    renderRouting();
  };
  card.querySelector('[data-act="up"]').onclick = () => moveRule(index, -1);
  card.querySelector('[data-act="down"]').onclick = () => moveRule(index, 1);
  return card;
}

function moveRule(index, dir) {
  const spec = ensureRouting();
  const j = index + dir;
  if (j < 0 || j >= spec.rules.length) return;
  [spec.rules[index], spec.rules[j]] = [spec.rules[j], spec.rules[index]];
  renderRouting();
}

function addRoutingRule() {
  const spec = ensureRouting();
  spec.rules.push({
    enabled: true, action: 'proxy',
    domain: [], full: [], geosite: [], geoip: [], ip: [],
    port: '', protocol: [], network: '', remark: '',
  });
  renderRouting();
}

// collectRouting refreshes the spec from the DOM and returns it for the
// save request (the rule fields are kept in state live, on every input).
function collectRouting() {
  const spec = ensureRouting();
  spec.domainStrategy = $('#routing-domain-strategy').value || 'AsIs';
  return spec;
}

// ---------- connection testing ----------

async function testConnection() {
  if (!state.current) return;
  const body = buildSavePayload();
  if (!body) return;
  const btn = $('#btn-test');
  const box = $('#test-result');
  btn.disabled = true;
  box.classList.remove('hidden');
  box.innerHTML = `<span class="muted">${escapeHtml(I18N.t('test.checking'))}</span>`;
  try {
    // We test the saved profile, so first save the current values.
    state.current = await putJSON('/profiles/' + encodeURIComponent(state.current.name), body);
    state.jsonDirty = false;
    const res = await postJSON('/test/' + encodeURIComponent(state.current.name), {});
    box.innerHTML = renderTestResult(res);
  } catch (e) {
    box.innerHTML = `<span class="bad">${escapeHtml(I18N.t('test.error', { msg: e.message }))}</span>`;
  } finally {
    btn.disabled = false;
  }
}

// translateTestStep localizes the step name/detail returned by the backend.
function translateTestStep(step) {
  let name = step.name;
  if (step.key) name = I18N.t('test.step.' + step.key, step.args);
  let detail = step.detail;
  if (step.detailKey) detail = I18N.t('test.step.' + step.detailKey, step.detailArgs);
  return { ...step, name, detail };
}

function testStepLine(rawStep) {
  const step = translateTestStep(rawStep);
  const mark = step.skipped ? '<span class="muted">—</span>'
    : (step.ok ? '<span class="ok">✔</span>' : '<span class="bad">✘</span>');
  const lat = (!step.skipped && step.latencyMs) ? ` <span class="muted">(${step.latencyMs} ${escapeHtml(I18N.t('test.ms'))})</span>` : '';
  const detail = step.detail ? ` — <span class="muted">${escapeHtml(step.detail)}</span>` : '';
  return `<div class="test-line">${mark} ${escapeHtml(step.name)}${lat}${detail}</div>`;
}

function renderTestResult(res) {
  const head = res.success
    ? `<div class="test-head ok">${escapeHtml(I18N.t('test.ok'))}</div>`
    : `<div class="test-head bad">${escapeHtml(I18N.t('test.errors'))}</div>`;
  return head + (res.steps ?? []).map(testStepLine).join('');
}

// renderLastCheck renders the persisted result of the last connection check
// (run automatically on profile start or triggered manually) for the stats tab.
function renderLastCheck(check) {
  const when = new Date(check.checkedAt).toLocaleString();
  return `<div class="stats-check">` +
    `<div class="stats-check-title">${escapeHtml(I18N.t('stats.checkTitle'))} — ${escapeHtml(when)}</div>` +
    renderTestResult(check) +
    `</div>`;
}

// ---------- speed test (download via the running Xray proxy) ----------

let speedtestTimer = null; // fast poll while a test is running
let speedtestInFlight = false; // a state request is in flight

function stopSpeedtestPoll() {
  if (speedtestTimer) { clearInterval(speedtestTimer); speedtestTimer = null; }
}

async function startSpeedtest() {
  if (!state.current) return;
  try {
    await postJSON('/profiles/' + encodeURIComponent(state.current.name) + '/speedtest', {});
    refreshSpeedtest();
  } catch (e) { toast(e.message, true); }
}

async function cancelSpeedtest() {
  if (!state.current) return;
  try {
    await api('/profiles/' + encodeURIComponent(state.current.name) + '/speedtest', { method: 'DELETE' });
    toast(I18N.t('speed.canceled'));
  } catch (e) { toast(e.message, true); }
  refreshSpeedtest();
}

// refreshSpeedtest loads the speed test state of the selected profile and
// keeps a fast poll running while the test is in progress.
async function refreshSpeedtest() {
  if (!state.current || state.editMode !== 'stats') { stopSpeedtestPoll(); return; }
  if (speedtestInFlight) return;
  const name = state.current.name;
  speedtestInFlight = true;
  let res = null;
  try { res = await api('/profiles/' + encodeURIComponent(name) + '/speedtest'); }
  catch { /* keep the previous block on a transient error */ }
  speedtestInFlight = false;
  if (!res || !state.current || state.current.name !== name || state.editMode !== 'stats') return;
  renderSpeedtest(res);
  if (res.running && !speedtestTimer) {
    speedtestTimer = setInterval(refreshSpeedtest, 500);
  } else if (!res.running) {
    stopSpeedtestPoll();
  }
}

// fmtMbps renders a megabit-per-second rate.
function fmtMbps(v) { return (Number(v) || 0).toFixed(2) + ' ' + I18N.t('speed.mbps'); }

// renderSpeedtest renders the live progress or the last result of the speed
// test into the dedicated box of the stats tab.
function renderSpeedtest(res) {
  const box = $('#speedtest-box');
  $('#btn-speedtest').disabled = res.running || res.busy;
  if (res.running) {
    const p = res.progress || {};
    // The target volume is known only when the server announced Content-Length.
    const known = (p.targetBytes || 0) > 0;
    const pct = known ? Math.min(100, Math.round((p.bytes || 0) * 100 / p.targetBytes)) : 0;
    const phase = I18N.t('speed.phase.' + (p.phase || 'latency'));
    const live = p.phase === 'download' ? ' — ' + fmtMbps(p.mbps) : '';
    const bar = known ? `<div class="speed-bar"><div class="speed-bar-fill"></div></div>` : '';
    const vol = known
      ? `${fmtBytes(p.bytes || 0)} / ${fmtBytes(p.targetBytes)}`
      : fmtBytes(p.bytes || 0);
    box.innerHTML = `<div class="stats-check">` +
      `<div class="stats-check-title">${escapeHtml(I18N.t('speed.title'))}</div>` +
      `<div>${escapeHtml(phase + live)}</div>` +
      bar +
      `<div class="muted">${escapeHtml(vol)}</div>` +
      `<div><button type="button" id="btn-speedtest-cancel" class="btn small">${escapeHtml(I18N.t('speed.cancel'))}</button></div>` +
      `</div>`;
    // Width is applied via the CSSOM, not an inline style attribute, which a
    // strict CSP ("default-src 'self'") would block as an inline style.
    if (known) {
      const fill = box.querySelector('.speed-bar-fill');
      if (fill) fill.style.width = pct + '%';
    }
    $('#btn-speedtest-cancel').onclick = cancelSpeedtest;
    return;
  }
  if (res.busy) {
    box.innerHTML = `<div class="muted">${escapeHtml(I18N.t('speed.busyOther'))}</div>`;
    return;
  }
  const r = res.result;
  if (!r) { box.innerHTML = ''; return; }
  const when = new Date(r.testedAt).toLocaleString();
  let body;
  if (r.ok) {
    body = `<div class="speed-result">` +
      `<span>📶 ${escapeHtml(I18N.t('speed.ping'))}: <b>${Number(r.latencyMs) || 0} ${escapeHtml(I18N.t('test.ms'))}</b></span>` +
      `<span>↓ <b>${escapeHtml(fmtMbps(r.mbps))}</b></span>` +
      `<span class="muted">${escapeHtml(fmtBytes(r.bytes))} · ${((Number(r.durationMs) || 0) / 1000).toFixed(1)} ${escapeHtml(I18N.t('time.sec'))}</span>` +
      `</div>`;
    if (r.timedOut) body += `<div class="muted">${escapeHtml(I18N.t('speed.timedOut'))}</div>`;
  } else if (r.errorKey === 'speed.canceled') {
    body = `<div class="muted">${escapeHtml(I18N.t('speed.canceled'))}</div>`;
  } else {
    body = `<div class="bad">${escapeHtml(I18N.t('speed.error', { msg: r.error || I18N.t('err.unknown') }))}</div>`;
  }
  box.innerHTML = `<div class="stats-check">` +
    `<div class="stats-check-title">${escapeHtml(I18N.t('speed.title'))} — ${escapeHtml(when)}</div>` +
    body + `</div>`;
}

// ---------- start/stop ----------

async function startSelected() {
  if (!state.current) { toast(I18N.t('toast.needProfile'), true); return; }
  const switching = state.status.running && state.status.profile !== state.current.name;
  try {
    await postJSON('/start/' + encodeURIComponent(state.current.name), {});
    toast(switching ? I18N.t('toast.xraySwitched', { profile: profileName(state.current) }) : I18N.t('toast.xrayStarted'));
  } catch (e) { toast(e.message, true); }
  refreshStatus();
}

async function stopXray() {
  try { await postJSON('/stop', {}); toast(I18N.t('toast.xrayStopped')); }
  catch (e) { toast(e.message, true); }
  refreshStatus();
}

async function restartXray() {
  try { await postJSON('/restart', {}); toast(I18N.t('toast.xrayRestarted')); }
  catch (e) { toast(e.message, true); }
  refreshStatus();
}

async function toggleSystemProxy(enable) {
  try {
    const res = await postJSON('/systemproxy', { enable });
    toast(enable ? I18N.t('toast.sysproxyOn', { server: res.server }) : I18N.t('toast.sysproxyOff'));
  } catch (e) { toast(e.message, true); }
  refreshStatus();
}

// ---------- settings ----------

function openSettings() {
  Promise.all([
    api('/settings'),
    api('/geodata').catch(() => null),
  ]).then(([st, geo]) => {
    state.settings = st;
    $('#set-mixed-port').value = st.mixedPort;
    $('#set-mixed-listen').value = st.mixedListen;
    $('#set-mixed-auth').value = st.mixedAuth;
    $('#set-mixed-user').value = st.mixedUser ?? '';
    $('#set-mixed-pass').value = st.mixedPass ?? '';
    $('#set-mixed-udp').checked = st.mixedUdp;
    $('#set-log-level').value = st.logLevel ?? 'warning';
    $('#set-dns').value = (st.dns ?? []).join(', ');
    $('#set-speedtest-url').value = st.speedtestUrl ?? '';
    if (geo) renderGeoSettings(geo);
    updateAuthVisibility();
    $('#settings-dialog').showModal();
  }).catch((e) => toast(e.message, true));
}

// renderGeoSettings fills the geodata fields and the file status block.
function renderGeoSettings(geo) {
  state.geo = geo;
  $('#geo-geoip-url').value = geo.geoipUrl ?? '';
  $('#geo-geosite-url').value = geo.geositeUrl ?? '';
  $('#geo-interval').value = geo.intervalHours ?? 48;
  $('#geo-enabled').checked = geo.enabled ?? true;
  renderGeoStatus(geo);
}

// renderGeoStatus shows the state of geoip.dat / geosite.dat (size, last
// download, errors).
function renderGeoStatus(geo) {
  const fmtSize = (n) => (n >= 1 << 20 ? (n / (1 << 20)).toFixed(1) + ' МБ' : Math.ceil(n / 1024) + ' КБ');
  const lines = (geo.files ?? []).map((f) => {
    let st;
    if (!f.exists) st = I18N.t('geo.missing');
    else st = fmtSize(f.size) + (f.modified ? ' · ' + new Date(f.modified).toLocaleString() : '');
    const lu = f.lastUpdate;
    if (lu) {
      st += lu.ok ? ' · ' + I18N.t('geo.updatedAt', { time: new Date(lu.at).toLocaleString() })
                  : ' · ' + I18N.t('geo.errorStatus', { msg: lu.error });
    }
    return '<div>' + escapeHtml(f.file) + ': ' + escapeHtml(st) + '</div>';
  });
  $('#geo-status').innerHTML = lines.join('');
}

async function updateGeodataNow() {
  const btn = $('#btn-geo-update');
  btn.disabled = true;
  try {
    const geo = await postJSON('/geodata/update', {});
    renderGeoSettings(geo);
    const failed = (geo.files ?? []).filter((f) => f.lastUpdate && !f.lastUpdate.ok);
    if (failed.length) toast(I18N.t('geo.errorStatus', { msg: failed.map((f) => f.lastUpdate.error).join('; ') }), true);
    else toast(I18N.t('toast.geoUpdated'));
  } catch (e) { toast(e.message, true); }
  btn.disabled = false;
}

// ---------- Xray core update ----------

// renderXrayVersionBadge updates the clickable Xray-version badge in the
// header: the installed version, a warning when the core is missing, or
// "version unknown" when it is installed but not detected. When a newer
// release is available the badge gets a yellow exclamation mark. Clicking
// the badge opens the Xray update dialog.
function renderXrayVersionBadge(st) {
  const el = $('#xray-version');
  let text;
  if (!st.xrayInstalled) {
    text = '⚠ ' + I18N.t('xray.version.notInstalled');
  } else if (st.xrayVersion) {
    text = 'v' + st.xrayVersion;
  } else {
    text = I18N.t('xrayupd.unknown');
  }
  const warn = !st.xrayInstalled;
  const mark = !warn && st.xrayUpdateAvailable
    ? '<span class="update-mark" title="' + escapeHtml(I18N.t('xray.version.updateAvailable')) + '">⚠</span>'
    : '';
  const html = escapeHtml(text) + mark;
  if (el.innerHTML !== html) el.innerHTML = html;
  el.classList.toggle('warn', warn);
}

// ---------- about dialog ----------

// renderAboutVersions fills the application and Xray core versions shown in
// the about dialog; the values come from the same /api/status response the
// header version badges use.
function renderAboutVersions() {
  const st = state.status || {};
  const lines = [];
  if (st.version) lines.push(I18N.t('about.appVersion', { version: 'v' + st.version }));
  if (st.xrayVersion) lines.push(I18N.t('about.xrayVersion', { version: 'v' + st.xrayVersion }));
  $('#about-versions').textContent = lines.join(' · ');
}

// openAboutDialog shows the about dialog with the project links. The status is
// polled by refreshStatus; it is fetched once more only when the dialog opens
// before the first poll has finished.
async function openAboutDialog() {
  if (!state.status) {
    try { state.status = await api('/status'); } catch { /* versions stay empty */ }
  }
  renderAboutVersions();
  $('#about-dialog').showModal();
}

// ---------- xrayGOUI app update ----------

// renderAppVersionBadge marks the application-version badge when a fresh
// xrayGOUI release is available. Checking happens in the background; the
// update itself is only installed on an explicit user command.
function renderAppVersionBadge(st) {
  const el = $('#app-version');
  if (!el) return;
  const avail = !!st.appUpdateAvailable;
  el.classList.toggle('update', avail);
  const mark = avail
    ? '<span class="update-mark" title="' + escapeHtml(I18N.t('app.version.updateAvailable')) + '">⚠</span>'
    : '';
  const html = escapeHtml('v' + (st.version || '')) + mark;
  if (el.innerHTML !== html) el.innerHTML = html;
}

// openAppUpdateDialog fetches the xrayGOUI update state and opens the dialog.
async function openAppUpdateDialog() {
  let st;
  try { st = await api('/appupdate'); }
  catch (e) { toast(e.message, true); return; }
  renderAppUpdate(st);
  $('#appupd-dialog').showModal();
}

// renderAppUpdate shows the running/latest xrayGOUI versions and configures
// the check/update buttons. Nothing is downloaded until the user clicks.
function renderAppUpdate(st) {
  state.appUpd = st;
  const lines = [];
  if (st.currentVersion) {
    lines.push(I18N.t('appupd.current', { version: 'v' + st.currentVersion }));
  }
  if (st.updateAvailable) {
    lines.push(I18N.t('appupd.available', { version: 'v' + st.latestVersion }));
  } else if (st.latestVersion) {
    lines.push(I18N.t('appupd.upToDate'));
  }
  if (st.latestVersion && st.publishedAt) {
    lines.push(I18N.t('appupd.published', { date: new Date(st.publishedAt).toLocaleDateString() }));
  }
  if (st.checkError) {
    lines.push(I18N.t('appupd.checkError', { msg: st.checkError }));
  } else if (!st.latestVersion && (!st.checkedAt || st.checkedAt === '0001-01-01T00:00:00Z')) {
    lines.push(I18N.t('appupd.notChecked'));
  }
  if (!st.supported) {
    lines.push(I18N.t('appupd.unsupported'));
  }
  $('#appupd-status').innerHTML = lines.map((l) => '<div>' + escapeHtml(l) + '</div>').join('');

  const btn = $('#btn-appupd-install');
  const canInstall = st.supported && !st.installing && st.updateAvailable && st.latestVersion;
  btn.classList.toggle('hidden', !canInstall);
  if (canInstall) btn.textContent = I18N.t('appupd.update', { version: 'v' + st.latestVersion });
  btn.disabled = !!st.installing;
}

// checkAppUpdate forces an immediate check for a fresh xrayGOUI release.
async function checkAppUpdate() {
  const btn = $('#btn-appupd-check');
  btn.disabled = true;
  btn.textContent = I18N.t('appupd.checking');
  try {
    const st = await postJSON('/appupdate/check', {});
    renderAppUpdate(st);
    if (st.checkError) toast(I18N.t('appupd.checkError', { msg: st.checkError }), true);
    else if (st.updateAvailable) toast(I18N.t('appupd.foundUpdate', { version: 'v' + st.latestVersion }));
    else toast(I18N.t('appupd.upToDate'));
  } catch (e) { toast(e.message, true); }
  btn.disabled = false;
  btn.textContent = I18N.t('appupd.check');
}

// installAppUpdate downloads and applies the update on the user's command:
// the backend stages the release, starts the helper, shuts down and the
// helper restarts the updated application. The page waits for the server
// to come back and then reloads itself.
async function installAppUpdate() {
  const st = state.appUpd;
  const version = st?.latestVersion ? 'v' + st.latestVersion : '';
  if (!confirm(I18N.t('appupd.confirm', { version }))) return;
  const btn = $('#btn-appupd-install');
  const checkBtn = $('#btn-appupd-check');
  btn.disabled = true;
  checkBtn.disabled = true;
  btn.textContent = I18N.t('appupd.installing');
  try {
    const res = await postJSON('/appupdate/install', {});
    toast(I18N.t('toast.appUpdInstalling', { version: 'v' + (res.version || '') }));
    $('#appupd-dialog').close();
    waitForRestart();
  } catch (e) {
    toast(e.message, true);
    btn.disabled = false;
    checkBtn.disabled = false;
    try { renderAppUpdate(await api('/appupdate')); } catch { /* ignore */ }
  }
}

// waitForRestart polls the backend until the updated application is back
// (or the timeout passes) and reloads the page to pick up the new web UI.
async function waitForRestart() {
  const el = document.createElement('div');
  el.id = 'restart-overlay';
  el.className = 'restart-overlay';
  el.innerHTML = '<div class="restart-box">' +
    escapeHtml(I18N.t('appupd.restarting')) +
    '<div class="restart-spinner"></div></div>';
  document.body.appendChild(el);

  const prevVersion = state.status?.version;
  let wentDown = false;
  const deadline = Date.now() + 90000;
  while (Date.now() < deadline) {
    await new Promise((r) => setTimeout(r, 1000));
    try {
      const res = await fetch('/api/status', { cache: 'no-store' });
      if (!res.ok) continue;
      const data = await res.json();
      // The new process answers: either it reports a different version or
      // the old one was seen shutting down in between.
      if ((data.version && data.version !== prevVersion) || wentDown) {
        window.location.reload();
        return;
      }
    } catch {
      // Connection refused during the restart — the old process is gone.
      wentDown = true;
    }
  }
  toast(I18N.t('appupd.restartTimeout'), true);
  window.location.reload();
}

// openXrayUpdateDialog fetches the Xray core state and opens the update dialog.
async function openXrayUpdateDialog() {
  let st;
  try { st = await api('/xrayupdate'); }
  catch (e) { toast(e.message, true); return; }
  renderXrayUpdate(st);
  $('#xrayupd-dialog').showModal();
}

// renderXrayUpdate shows the installed/latest Xray versions and configures
// the check/install buttons.
function renderXrayUpdate(st) {
  state.xrayUpd = st;
  const lines = [];
  if (st.installed) {
    lines.push(I18N.t('xrayupd.installed', { version: 'v' + (st.installedVersion || I18N.t('xrayupd.unknown')) }));
  } else {
    lines.push(I18N.t('xrayupd.notInstalled'));
  }
  if (st.latestVersion) {
    if (st.updateAvailable) {
      lines.push(I18N.t('xrayupd.available', { version: 'v' + st.latestVersion }));
    } else if (st.installed) {
      lines.push(I18N.t('xrayupd.upToDate'));
    }
    if (st.publishedAt) {
      lines.push(I18N.t('xrayupd.published', { date: new Date(st.publishedAt).toLocaleDateString() }));
    }
  } else if (st.checkError) {
    lines.push(I18N.t('xrayupd.checkError', { msg: st.checkError }));
  } else if (!st.checkedAt || st.checkedAt === '0001-01-01T00:00:00Z') {
    lines.push(I18N.t('xrayupd.notChecked'));
  }
  if (st.checkError && st.latestVersion) {
    lines.push(I18N.t('xrayupd.checkError', { msg: st.checkError }));
  }
  $('#xrayupd-status').innerHTML = lines.map((l) => '<div>' + escapeHtml(l) + '</div>').join('');

  const btn = $('#btn-xrayupd-install');
  const canInstall = st.supported && !st.installing &&
    (!st.installed || (st.updateAvailable && st.latestVersion));
  btn.classList.toggle('hidden', !canInstall);
  if (canInstall) {
    if (st.installed) btn.textContent = I18N.t('xrayupd.update', { version: 'v' + st.latestVersion });
    else btn.textContent = I18N.t('xrayupd.install', { version: st.latestVersion ? 'v' + st.latestVersion : '' });
  }
  btn.disabled = st.installing;
}

// checkXrayUpdate forces an immediate check for a fresh release.
async function checkXrayUpdate() {
  const btn = $('#btn-xrayupd-check');
  btn.disabled = true;
  btn.textContent = I18N.t('xrayupd.checking');
  try {
    const st = await postJSON('/xrayupdate/check', {});
    renderXrayUpdate(st);
    if (st.checkError) toast(I18N.t('xrayupd.checkError', { msg: st.checkError }), true);
    else if (st.updateAvailable || !st.installed) toast(I18N.t('xrayupd.foundUpdate', { version: 'v' + st.latestVersion }));
    else toast(I18N.t('xrayupd.upToDate'));
  } catch (e) { toast(e.message, true); }
  btn.disabled = false;
  btn.textContent = I18N.t('xrayupd.check');
}

// installXrayUpdate installs or updates the Xray binary; a running Xray is
// stopped and restarted by the backend.
async function installXrayUpdate() {
  const st = state.xrayUpd;
  const version = st?.latestVersion ? 'v' + st.latestVersion : '';
  if (!confirm(I18N.t('xrayupd.confirm', { version }))) return;
  const btn = $('#btn-xrayupd-install');
  const checkBtn = $('#btn-xrayupd-check');
  btn.disabled = true;
  checkBtn.disabled = true;
  btn.textContent = I18N.t('xrayupd.installing');
  try {
    const res = await postJSON('/xrayupdate/install', {});
    toast(I18N.t(st?.installed ? 'toast.xrayUpdUpdated' : 'toast.xrayUpdInstalled', { version: 'v' + (res.version || '') }));
    $('#xrayupd-dialog').close();
    refreshStatus();
  } catch (e) {
    toast(e.message, true);
    try { renderXrayUpdate(await api('/xrayupdate')); } catch { /* ignore */ }
  }
  checkBtn.disabled = false;
}

function updateAuthVisibility() {
  const isPass = $('#set-mixed-auth').value === 'password';
  $('#set-credentials').classList.toggle('hidden', !isPass);
}

async function saveSettings() {
  const dns = $('#set-dns').value.split(',').map((s) => s.trim()).filter(Boolean);
  const body = {
    mixedPort: Number($('#set-mixed-port').value),
    mixedListen: $('#set-mixed-listen').value.trim() || '127.0.0.1',
    mixedAuth: $('#set-mixed-auth').value,
    mixedUser: $('#set-mixed-user').value.trim(),
    mixedPass: $('#set-mixed-pass').value,
    mixedUdp: $('#set-mixed-udp').checked,
    logLevel: $('#set-log-level').value,
    dns,
    speedtestUrl: $('#set-speedtest-url').value.trim(),
  };
  const geoBody = {
    geoipUrl: $('#geo-geoip-url').value.trim(),
    geositeUrl: $('#geo-geosite-url').value.trim(),
    intervalHours: Number($('#geo-interval').value) || 48,
    enabled: $('#geo-enabled').checked,
  };
  try {
    await putJSON('/settings', body);
    try {
      const geo = await putJSON('/geodata', geoBody);
      renderGeoSettings(geo);
    } catch (e) { toast(e.message, true); }
    $('#settings-dialog').close();
    toast(I18N.t('toast.settingsSaved'));
    refreshStatus();
  } catch (e) { toast(e.message, true); }
}

// ---------- logs ----------

// initLogsResizer enables dragging the top edge of the logs section to resize it.
// The chosen height is persisted in localStorage('logsHeight').
function initLogsResizer() {
  const section = $('#logs-section');
  const handle = $('#logs-resizer');
  const MIN_H = 90;

  const maxH = () => Math.max(MIN_H, Math.round(window.innerHeight * 0.9));

  // Restore a previously saved height, clamped to the allowed range.
  const saved = parseInt(localStorage.getItem('logsHeight'), 10);
  if (!isNaN(saved)) section.style.height = Math.min(Math.max(saved, MIN_H), maxH()) + 'px';

  window.addEventListener('resize', () => {
    const h = parseInt(section.style.height, 10);
    if (h > maxH()) section.style.height = maxH() + 'px';
  });

  handle.addEventListener('mousedown', (e) => {
    e.preventDefault();
    const startY = e.clientY;
    const startH = section.getBoundingClientRect().height;
    document.body.classList.add('resizing-logs');

    const onMove = (ev) => {
      const h = Math.min(Math.max(startH + (startY - ev.clientY), MIN_H), maxH());
      section.style.height = h + 'px';
    };
    const onUp = () => {
      document.removeEventListener('mousemove', onMove);
      document.removeEventListener('mouseup', onUp);
      document.body.classList.remove('resizing-logs');
      localStorage.setItem('logsHeight', parseInt(section.style.height, 10));
    };
    document.addEventListener('mousemove', onMove);
    document.addEventListener('mouseup', onUp);
  });
}

// initSideResizer enables dragging the right edge of the profiles panel to
// resize it. The chosen width is persisted in localStorage('sideWidth').
function initSideResizer() {
  const aside = document.querySelector('aside');
  const handle = $('#side-resizer');
  const MIN_W = 150;
  const maxW = () => Math.floor(window.innerWidth * 0.5);

  // Restore a previously saved width, clamped to the allowed range.
  const saved = parseInt(localStorage.getItem('sideWidth'), 10);
  if (!isNaN(saved)) aside.style.width = Math.min(Math.max(saved, MIN_W), maxW()) + 'px';

  window.addEventListener('resize', () => {
    const w = parseInt(aside.style.width, 10) || 230;
    if (w > maxW()) aside.style.width = maxW() + 'px';
  });

  handle.addEventListener('mousedown', (e) => {
    e.preventDefault();
    const startX = e.clientX;
    const startW = aside.getBoundingClientRect().width;
    document.body.classList.add('resizing-side');

    const onMove = (ev) => {
      const w = Math.min(Math.max(startW + ev.clientX - startX, MIN_W), maxW());
      aside.style.width = w + 'px';
    };
    const onUp = () => {
      document.removeEventListener('mousemove', onMove);
      document.removeEventListener('mouseup', onUp);
      document.body.classList.remove('resizing-side');
      localStorage.setItem('sideWidth', parseInt(aside.style.width, 10));
    };
    document.addEventListener('mousemove', onMove);
    document.addEventListener('mouseup', onUp);
  });
}

async function refreshLogs() {
  const target = document.querySelector('input[name="logfile"]:checked').value;
  const profile = (state.status && state.status.runner.running && state.status.runner.profile) ||
    (state.current && state.current.name) || '';
  const el = $('#logs');
  if (!profile) { el.textContent = I18N.t('logs.noProfile'); return; }
  try {
    const res = await api(`/logs?target=${target}&tail=300&profile=${encodeURIComponent(profile)}`);
    el.textContent = res.text || I18N.t('logs.empty');
    el.scrollTop = el.scrollHeight;
  } catch (e) { el.textContent = I18N.t('logs.error', { msg: e.message }); }
}

// ---------- language ----------

// onLangChange re-renders all dynamic parts of the UI in the new language.
function onLangChange(lang) {
  I18N.setLang(lang);
  $('#lang-select').value = I18N.lang;
  renderProfiles();
  if (state.current && !$('#profile-form').classList.contains('hidden')) {
    // Preserve unsaved input values before rebuilding the form.
    if (state.editMode === 'form') collectForm();
    renderForm();
  }
  if ($('#routing-dialog').open) {
    renderRouting();
  }
  if ($('#subs-dialog').open) {
    renderSubscriptions();
    $('#btn-subs-ok').textContent = I18N.t(subsState.editingId ? 'subs.save' : 'subs.add');
  }
  if ($('#about-dialog').open) renderAboutVersions();

  if (state.editMode === 'stats') refreshProfileStats();
  refreshStatus();
  refreshLogs();
}

// ---------- initialization ----------

function init() {
  // Native form submission (e.g. pressing Enter) is disabled here instead of
  // with inline onsubmit="return false" handlers, which a strict CSP
  // ("default-src 'self'") blocks as inline event handlers.
  document.querySelectorAll('form').forEach((f) => {
    f.addEventListener('submit', (e) => e.preventDefault());
  });
  $('#btn-start').onclick = startSelected;
  $('#btn-stop').onclick = stopXray;
  $('#btn-restart').onclick = restartXray;
  $('#sysproxy').onchange = (e) => toggleSystemProxy(e.target.checked);
  $('#btn-save').onclick = saveProfile;
  $('#btn-delete').onclick = deleteProfile;
  $('#btn-test').onclick = testConnection;

  document.querySelectorAll('#editor-tabs .tab').forEach((b) => {
    b.onclick = () => switchTab(b.dataset.tab);
  });
  $('#btn-json-format').onclick = formatJson;
  $('#json-full-view').addEventListener('change', (e) => setJsonFullView(e.target.checked));
  $('#json-editor').addEventListener('input', () => { state.jsonDirty = true; refreshJsonHighlight(); });
  $('#json-editor').addEventListener('scroll', syncJsonHighlight);
  $('#btn-stats-refresh').onclick = refreshProfileStats;
  $('#btn-speedtest').onclick = startSpeedtest;

  $('#btn-add').onclick = () => { $('#new-profile-name').value = ''; $('#name-dialog').showModal(); };
  $('#btn-name-cancel').onclick = () => $('#name-dialog').close();
  $('#btn-name-ok').onclick = () => {
    const name = $('#new-profile-name').value.trim();
    if (!name) { toast(I18N.t('toast.needProfileName'), true); return; }
    createProfile(name);
  };

  $('#btn-rename-cancel').onclick = () => { renameState.name = null; $('#rename-dialog').close(); };
  $('#btn-rename-ok').onclick = renameProfile;
  // Enter in the rename field confirms the dialog (the forms suppress their
  // native submit, see the listener above).
  $('#rename-input').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); renameProfile(); }
  });

  $('#btn-import').onclick = openImportDialog;
  $('#btn-import-cancel').onclick = () => $('#import-dialog').close();
  $('#btn-import-ok').onclick = importProfile;

  $('#btn-routing').onclick = openRoutingDialog;
  $('#btn-routing-cancel').onclick = () => $('#routing-dialog').close();
  $('#btn-routing-save').onclick = saveRouting;
  $('#btn-routing-add').onclick = addRoutingRule;

  $('#btn-subs').onclick = openSubsDialog;
  $('#btn-subs-cancel').onclick = () => $('#subs-dialog').close();
  $('#btn-subs-ok').onclick = saveSubscription;

  $('#btn-settings').onclick = openSettings;
  $('#btn-settings-cancel').onclick = () => $('#settings-dialog').close();
  $('#btn-settings-save').onclick = saveSettings;
  $('#btn-geo-update').onclick = updateGeodataNow;
  $('#xray-version').onclick = openXrayUpdateDialog;
  $('#btn-xrayupd-check').onclick = checkXrayUpdate;
  $('#btn-xrayupd-install').onclick = installXrayUpdate;
  $('#btn-xrayupd-close').onclick = () => $('#xrayupd-dialog').close();
  $('#app-version').onclick = openAppUpdateDialog;
  $('#btn-appupd-check').onclick = checkAppUpdate;
  $('#btn-appupd-install').onclick = installAppUpdate;
  $('#btn-appupd-close').onclick = () => $('#appupd-dialog').close();
  $('#btn-about').onclick = openAboutDialog;
  $('#btn-about-close').onclick = () => $('#about-dialog').close();
  // «Проверить обновления» closes the about dialog and opens the update dialog.
  $('#btn-about-check').onclick = () => { $('#about-dialog').close(); openAppUpdateDialog(); };
  $('#set-mixed-auth').onchange = updateAuthVisibility;

  $('#btn-logs').onclick = refreshLogs;
  document.querySelectorAll('input[name="logfile"]').forEach((r) => { r.onchange = refreshLogs; });
  initLogsResizer();
  initSideResizer();

  $('#lang-select').value = I18N.lang;
  $('#lang-select').onchange = (e) => onLangChange(e.target.value);
  document.documentElement.lang = I18N.lang;
  I18N.apply();

  loadProfiles().catch((e) => toast(e.message, true));
  refreshStatus();
  refreshLogs();
  setInterval(refreshStatus, 2000);
  setInterval(() => { if ($('#logs-auto').checked) refreshLogs(); }, 3000);
  // The stats tab refreshes while it is visible.
  setInterval(() => {
    if (state.current && state.editMode === 'stats' && !$('#stats-block').classList.contains('hidden')) {
      refreshProfileStats();
    }
  }, 3000);
}

document.addEventListener('DOMContentLoaded', init);
