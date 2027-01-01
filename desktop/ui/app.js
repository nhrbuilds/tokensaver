'use strict';

const $ = (id) => document.getElementById(id);
const all = (selector) => document.querySelectorAll(selector);
const api = window.go.main.App;
let supportsTray = false;
const icons = {
  help: 'M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0ZM9 9a3 3 0 1 1 5 2.2c-1 .9-2 1.1-2 2.8M12 17v.1',
  grid: 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
  tools:
    'M4 5h6m5 0h5M4 12h11m4 0h1M4 19h1m4 0h11M14 5a2 2 0 1 1-4 0 2 2 0 0 1 4 0M19 12a2 2 0 1 1-4 0 2 2 0 0 1 4 0M9 19a2 2 0 1 1-4 0 2 2 0 0 1 4 0',
  settings:
    'M10 3h4l.6 2.5 2 .9 2.2-1.2 2 3.5-1.9 1.8v3l1.9 1.8-2 3.5-2.2-1.2-2 .9L14 21h-4l-.6-2.5-2-.9-2.2 1.2-2-3.5 1.9-1.8v-3L3.2 8.7l2-3.5 2.2 1.2 2-.9zM15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0',
  folder: 'M3 6a2 2 0 0 1 2-2h5l3 3h6a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM3 10h18',
  plug: 'm13 8 3-5m2 8 3-5M9 6l11 7m-2-1-2 3a5 5 0 0 1-9-5l3-3M8 16l-2 3H3',
  search: 'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0Zm-2 5 6 6',
  note: 'M12 4H5a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h13a2 2 0 0 0 2-2v-7M9 15l1-4 9-9 3 3-9 9Z',
  pulse: 'M2 12h5l3-9 4 18 3-9h5',
  monitor: 'M4 4H20Q22 4 22 6V15Q22 17 20 17H4Q2 17 2 15V6Q2 4 4 4M12 17v4M8 21h8',
  moon: 'M21 13A9 9 0 1 1 11 3a7 7 0 0 0 10 10Z',
  sun: 'M16 12a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5',
  down: 'm6 9 6 6 6-6',
  lock: 'M5 10h14v11H5ZM8 10V7a4 4 0 0 1 8 0v3m-4 4v3',
  copy: 'M9 9h12v12H9ZM15 5V3H3v12h2',
  refresh: 'M20 9a8 8 0 1 0-.5 7M20 4v5h-5',
  close: 'M7 7l10 10M17 7 7 17',
};
function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  const path = document.createElementNS(svg.namespaceURI, 'path');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('fill', 'none');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '1.75');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  path.setAttribute('d', icons[name]);
  svg.append(path);
  return svg;
}
for (const node of all('[data-icon]')) node.append(icon(node.dataset.icon));

const agents = new Map();
function populateAgents(list) {
  if (agents.size) return;
  for (const { id, name, guide } of list) {
    agents.set(id, { name, guide });
  }
  const choices = list.map(({ id, name }) => ({ value: id, label: name, icon: () => agentMark(id) }));
  dropdowns.agent.setItems(choices);
}

const appearance = matchMedia('(prefers-color-scheme: dark)');
let theme = 'system';
try {
  theme = localStorage.getItem('theme') || theme;
} catch {}
function paint() {
  document.documentElement.dataset.mode =
    theme === 'system' ? (appearance.matches ? 'dark' : 'light') : theme;
  for (const b of all('[data-theme]')) b.setAttribute('aria-pressed', String(theme === b.dataset.theme));
}
appearance.addEventListener('change', paint);
paint();

let root = '',
  page = 'overview',
  noticeTimer,
  trayFailure,
  trayStatusRequest = 0,
  trayStartPromise,
  pendingSection,
  // The page whose content is on screen. Refreshing it swaps content in place.
  drawn;
function notify(message) {
  clearTimeout(noticeTimer);
  $('notice').textContent = message;
  $('notice').hidden = false;
  noticeTimer = setTimeout(() => ($('notice').hidden = true), 3000);
}
function report(error) {
  $('error').querySelector('span').textContent = String(error);
  $('error').hidden = false;
}
$('error').querySelector('button').onclick = () => ($('error').hidden = true);
for (const button of all('[data-theme]'))
  button.onclick = () => {
    theme = button.dataset.theme;
    paint();
    try {
      localStorage.setItem('theme', theme);
    } catch {
      notify('Theme applied for this session only.');
    }
  };

// Keep project changes and CLI responses ordered, including native file dialogs.
async function run(action) {
  if (document.body.hasAttribute('aria-busy')) return;
  const active = document.activeElement;
  document.body.setAttribute('aria-busy', 'true');
  $('error').hidden = true;
  const controls = all('button:enabled,input:enabled,textarea:enabled');
  controls.forEach((n) => (n.disabled = true));
  const timer = setTimeout(() => {
    clearTimeout(noticeTimer);
    $('notice').textContent = 'Working…';
    $('notice').hidden = false;
  }, 600);
  try {
    await action();
  } catch (e) {
    report(e);
  } finally {
    clearTimeout(timer);
    if ($('notice').textContent === 'Working…') $('notice').hidden = true;
    controls.forEach((n) => (n.disabled = false));
    syncFolderControls();
    document.body.removeAttribute('aria-busy');
    if (pendingSection) queueMicrotask(openPendingSection);
    const target = active && document.activeElement === document.body && focusTarget(active);
    if (target?.offsetWidth) target.focus({ preventScroll: true });
  }
}
// A refresh replaces rows and their buttons. Find the control that took over.
function focusTarget(node) {
  if (node.isConnected) return node;
  for (const name of ['aria-label', 'data-metric']) {
    const value = node.getAttribute(name);
    if (value) return document.querySelector('[' + name + '="' + CSS.escape(value) + '"]');
  }
}
function click(id, action) {
  $(id).onclick = () => run(action);
}
function onSubmit(id, action) {
  $(id).onsubmit = (e) => {
    e.preventDefault();
    run(action);
  };
}
function clearResult() {
  $('result').hidden = true;
  $('output').textContent = '';
}
function result(label, text) {
  $('result-label').textContent = label;
  $('output').textContent = text;
  $('result').hidden = false;
  $('output').scrollTop = 0;
  $('result').scrollIntoView({ block: 'nearest' });
}
for (const b of all('[data-copy]'))
  b.onclick = () =>
    run(async () => {
      const text = $(b.dataset.copy).textContent;
      if (!text) throw Error('There is no output to copy.');
      await api.Copy(text);
      if (b.dataset.copy === 'agent-snippet') $('copy-label').textContent = 'Copied';
      else notify('Copied to clipboard');
    });

async function show(next) {
  if (!supportsTray && next === 'tray') next = 'usage';
  if (!supportsTray && next === 'agents') singleProject = true;
  page = next;
  drawn = undefined;
  clearResult();
  const group = { read: 'brief', doctor: 'tray', usage: 'tray', connect: 'agents' }[next] || next;
  const dashboard = next === 'overview' || next === 'activity';
  const tabs = document.querySelector('.panel-tabs[data-group="' + group + '"]');
  $('page-name').hidden = Boolean(tabs);
  for (const nav of all('.panel-tabs')) nav.hidden = nav !== tabs;
  for (const tab of all('[data-panel]')) {
    if (tab.dataset.panel === next) tab.setAttribute('aria-current', 'page');
    else tab.removeAttribute('aria-current');
  }
  $('page-name').textContent = document.querySelector('[data-view="' + group + '"]').textContent;
  renderFolderFields();
  for (const section of all('section')) section.hidden = section.id !== (dashboard ? 'dashboard' : next);
  for (const button of all('[data-view]')) {
    if (button.dataset.view === group) button.setAttribute('aria-current', 'page');
    else button.removeAttribute('aria-current');
  }
  document.querySelector('.scroll').scrollTop = 0;
  if (dashboard) return renderDashboard();
  disposeChart();
  if (next === 'agents') return renderAgents();
  if (next === 'connect' && root) await profile();
  else if (next === 'usage') await usage();
  else if (next === 'tray') await refreshTrayStatus();
}
for (const b of all('[data-panel]')) b.onclick = () => run(() => show(b.dataset.panel));
for (const b of all('[data-view]'))
  b.onclick = () =>
    run(() => {
      if (b.dataset.view === 'agents') singleProject = false;
      return show(b.dataset.view);
    });

// Only pages that read project files use the selected folder.
async function setProject(path) {
  if (!path) return;
  if (path !== root) {
    root = path;
    await rememberProject(path);
    for (const id of ['task', 'file', 'match', 'path']) $(id).value = '';
    for (const id of ['profile', 'usage-data']) $(id).textContent = '';
    updateScope('project');
  }
  await show(page);
}
for (const b of all('.cancel')) b.onclick = () => b.closest('dialog').close();
onSubmit('path-form', async () => {
  $('path-dialog').close();
  await setProject(await api.Project($('path').value));
});

async function profile() {
  const agent = $('agent').value,
    batch = $('tools').value === 'batch';
  $('profile').textContent = '';
  $('format').textContent = agents.get(agent).name + ' · ' + profileFormat(agent);
  $('destination').textContent = agents.get(agent).guide;
  $('tool-note').textContent =
    (batch
      ? 'Read files individually or in batches.'
      : 'Includes search, symbols and prompt preparation.') +
    ' Shell and cache are off. Agents can read private files in this folder.';
  $('profile').textContent = await api.Profile(root, agent, batch);
}
for (const id of ['agent', 'tools']) $(id).onchange = () => run(profile);
$('task').oninput = $('file').oninput = $('match').oninput = clearResult;
onSubmit('draft', async () => {
  clearResult();
  result('Prompt for review', await api.Brief(root, $('task').value));
});
click('pick', async () => {
  const path = await api.ChooseFile(root);
  if (path) {
    clearResult();
    $('file').value = path;
  }
});
onSubmit('find', async () => {
  clearResult();
  result('Matching lines', await api.Read(root, $('file').value, $('match').value));
});

async function diagnostics() {
  if (page !== 'doctor') await show('doctor');
  clearResult();
  const report = await api.Diagnostics();
  const text = report.problem ? report.text.trimEnd() + '\nfail ' + report.problem : report.text;
  result(report.passed ? 'Required checks passed' : 'A required check failed', text);
  $('result').dataset.state = report.passed ? 'passed' : 'failed';
}
for (const id of ['run', 'verify']) click(id, diagnostics);
const checkMarks = { passed: '✓', failed: '✕', skipped: '—', unavailable: '!' };
const checkWords = { passed: 'Passed', failed: 'Failed', skipped: 'Not tested', unavailable: 'Unavailable' };
function renderChecks(report) {
  const area = $('probe-results');
  area.replaceChildren();
  area.dataset.state = report.state;
  add(area, 'strong', {
    passed: 'Every check passed',
    partial: 'Some checks did not pass',
    failed: 'The checks did not pass',
  }[report.state]).className = 'check-summary';
  const list = add(area, 'ul');
  list.className = 'checks';
  for (const c of report.checks) {
    const item = add(list, 'li');
    item.dataset.state = c.state;
    item.dataset.check = c.id;
    const mark = add(item, 'span', checkMarks[c.state]);
    mark.className = 'check-mark';
    mark.setAttribute('aria-label', checkWords[c.state]);
    const body = add(item, 'div');
    add(body, 'strong', c.label);
    add(body, 'p', c.detail);
    if (c.fix) add(body, 'p', c.fix).className = 'fix';
  }
  area.hidden = false;
}
click('probe', async () => {
  $('probe-results').hidden = true;
  renderChecks(await api.TestConnection());
  await refreshTrayStatus();
});
function startTray() {
  if (trayStartPromise) return trayStartPromise;
  ++trayStatusRequest;
  trayFailure = '';
  paintTrayStatus('Starting…', 'checking');
  $('start').hidden = true;
  trayStartPromise = api
    .StartTray()
    .catch((error) => {
      trayFailure = String(error).replace(/^tokensaver command failed: (tray startup failed: )?/, '');
      // The CLI suggests a terminal command. Desktop users need the setup choice.
      if (/no StatusNotifier tray host/.test(trayFailure))
        trayFailure = 'Can’t start: no system tray is available. Use One project setup instead.';
    })
    .finally(() => {
      trayStartPromise = undefined;
      refreshTrayStatus();
    });
  return trayStartPromise;
}
function paintTrayStatus(text, state) {
  const status = $('tray-status');
  status.textContent = text;
  status.dataset.state = state;
  $('health').dataset.state = state;
  $('health').title = text;
  $('health-text').textContent =
    state === 'running' ? 'Shared server on' : state === 'checking' ? 'Starting server…' : 'Shared server off';
}
// One refresh at a time. A newer request discards an older answer.
let trayRefreshing = false;
async function refreshTrayStatus() {
  if (trayStartPromise || trayRefreshing) return;
  trayRefreshing = true;
  const request = ++trayStatusRequest;
  const view = page,
    seen = liveRender;
  const detailed = view === 'tray';
  // Pages that show connections get them from this request, not a second poll.
  let live = livePages.includes(view);
  let details = { state: 'stopped', agents: [] };
  try {
    details = detailed || live
      ? await api.TrayDetails()
      : await api.TrayStatus().then(
          () => ({ state: 'running' }),
          () => ({ state: 'stopped' }),
        );
  } catch {
    live = false;
  } finally {
    trayRefreshing = false;
  }
  if (request !== trayStatusRequest) return;
  if (details.state === 'running') {
    trayFailure = '';
    paintTrayStatus('Running', 'running');
    $('start').hidden = true;
  } else {
    paintTrayStatus(
      trayFailure ||
        (details.state === 'unverified'
          ? 'Another program is using the TokenSaver port'
          : 'Shared server stopped. Agents set up for one project can still connect directly.'),
      'stopped',
    );
    $('start').hidden = details.state === 'unverified';
  }
  if (detailed && page === 'tray') {
    renderTray(details);
    await renderAccess();
  } else if (live) refreshLive(details, seen, view);
}
function connectedSince(value) {
  const date = new Date(value);
  if (!value || isNaN(date)) return '';
  const time = date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  return date.toDateString() === new Date().toDateString()
    ? 'Since ' + time
    : 'Since ' + date.toLocaleDateString([], { month: 'short', day: 'numeric' }) + ', ' + time;
}
const plural = (n, word) => number(n) + ' ' + word + (n === 1 ? '' : 's');
function routeText(a) {
  const parts = [];
  if (a.mcp) parts.push(plural(a.mcp, 'MCP session'));
  if (a.proxy) parts.push(plural(a.proxy, 'proxy connection'));
  return parts.join(' · ');
}
function trayRow(list, mark, name, detail, since, activity) {
  const row = add(list, 'div');
  row.className = 'line tray-agent';
  row.append(mark);
  const text = add(row, 'div');
  add(text, 'strong', name);
  add(text, 'small', detail);
  add(row, 'small', since);
  add(row, 'small', activity);
  return row;
}
function unknownMark() {
  const mark = document.createElement('span');
  mark.className = 'agent-mark unknown-mark';
  mark.setAttribute('aria-hidden', 'true');
  mark.textContent = '?';
  return mark;
}
function renderTray(d) {
  const running = d.state === 'running';
  const sessions = d.shared + d.direct;
  $('tray-meta').textContent = running
    ? d.address + ' · Read only · shell and cache off. Agents set up for All workspaces connect here.'
    : d.state === 'unverified'
      ? 'A program on ' + d.address + ' did not prove it is TokenSaver. Quit other TokenSaver copies, or the program using this port, then start the server.'
      : 'Agents set up for All workspaces need the shared server. One project setups start their own direct connection.';
  $('tray-count').textContent = number(d.agents.length);
  $('tray-count-note').textContent = d.unidentified ? '+ ' + plural(d.unidentified, 'unidentified client') : '';
  $('tray-sessions').textContent = number(sessions);
  $('tray-sessions-note').textContent =
    sessions || running ? (running ? number(d.shared) + ' shared · ' : '') + number(d.direct) + ' direct' : '';
  $('tray-proxy').textContent = number(d.proxy);
  $('tray-lifetime').textContent = (d.lifetime || '—')
    .replace('Lifetime savings unavailable', 'Unavailable')
    .replace(/^Lifetime · /, '')
    .replace(/ tokens saved/, ' tokens')
    .replace(/ tokens extra/, ' extra tokens')
    .replace(/^~/, '≈ ');
  const note = $('tray-note');
  note.hidden = !d.legacy;
  note.textContent = d.legacy
    ? 'This shared server is an older version that reports session counts without agent names. Quit it from the tray icon and reopen TokenSaver to see which agents are connected.'
    : '';
  const list = $('tray-agents');
  list.replaceChildren();
  for (const a of d.agents) {
    const saved = a.compared
      ? ' · ≈ ' + compactTokens(Math.abs(a.saved)) + (a.saved < 0 ? ' extra' : ' saved')
      : '';
    const row = trayRow(
      list,
      a.id ? agentMark(a.id) : unknownMark(),
      a.name,
      routeText(a),
      connectedSince(a.since),
      a.calls ? plural(a.calls, 'call') + ' today' + saved : 'No calls today',
    );
    row.dataset.agent = a.name;
  }
  if (d.legacy && d.shared)
    trayRow(list, unknownMark(), 'Shared server sessions', plural(d.shared, 'MCP session') + ' · names not reported', '', '').dataset.agent = 'legacy';
  if (d.unidentified)
    trayRow(
      list,
      unknownMark(),
      plural(d.unidentified, 'unidentified client'),
      'Connected, but the client did not send a recognized app name',
      '',
      '',
    ).dataset.agent = 'unidentified';
  if (!list.childElementCount)
    add(
      list,
      'p',
      running
        ? 'No agents connected. Start a local chat in an agent that is set up, then check here.'
        : 'No agents connected.',
    ).className = 'empty';
}
let accessOpen = false;
async function renderAccess() {
  let data;
  try {
    data = await api.TrayAccess();
  } catch (error) {
    $('access-summary').textContent = 'Folder access could not be read. ' + error;
    $('manage-access').hidden = true;
    $('access-list').hidden = $('access-help').hidden = true;
    return;
  }
  const grants = data.grants || [];
  const button = $('manage-access');
  button.hidden = !grants.length;
  if (!grants.length) accessOpen = false;
  button.setAttribute('aria-expanded', String(accessOpen));
  button.textContent = accessOpen ? 'Hide list' : 'Manage access';
  $('access-summary').textContent = grants.length
    ? plural(grants.length, 'folder') +
      (grants.length === 1 ? ' is' : ' are') +
      ' available to agents through the shared server, with read and inspect access.'
    : 'No folders yet. When an agent set up for All workspaces opens a folder, it is added here automatically.';
  if (data.invalid)
    $('access-summary').textContent += ' ' + plural(data.invalid, 'unreadable record') + ' ignored.';
  const list = $('access-list');
  list.hidden = $('access-help').hidden = !accessOpen;
  list.replaceChildren();
  if (!accessOpen) return;
  for (const g of grants) {
    const row = add(list, 'div');
    row.className = 'line access-row';
    row.dataset.root = g.root;
    const icon_ = icon('folder');
    icon_.classList.add('access-icon');
    row.append(icon_);
    const text = add(row, 'div');
    const name = add(text, 'strong', g.name || g.root);
    name.title = g.root;
    const path = add(text, 'small', g.missing ? 'Folder not found · ' + g.root : g.root);
    path.title = g.root;
    const revoke = add(row, 'button', 'Revoke…');
    revoke.onclick = () => revokeAccess(g);
    revoke.className = 'secondary';
    revoke.setAttribute('aria-label', 'Revoke access to ' + (g.name || g.root));
  }
}
$('manage-access').onclick = () =>
  run(async () => {
    accessOpen = !accessOpen;
    await renderAccess();
  });
// A custom confirmation keeps the app's styling and keyboard behavior.
function confirmAction(title, body, label) {
  const dialog = $('confirm-dialog');
  $('confirm-title').textContent = title;
  const area = $('confirm-body');
  area.replaceChildren();
  for (const part of body) {
    if (part.code) {
      const code = add(area, 'code', part.code);
      code.tabIndex = 0;
    } else add(area, 'p', part);
  }
  $('confirm-ok').textContent = label;
  return new Promise((resolve) => {
    const finish = (value) => {
      dialog.onclose = null;
      resolve(value);
    };
    $('confirm-ok').onclick = () => {
      dialog.returnValue = 'ok';
      dialog.close();
    };
    dialog.returnValue = '';
    dialog.onclose = () => finish(dialog.returnValue === 'ok');
    dialog.showModal();
    $('confirm-cancel').focus();
  });
}
async function revokeAccess(g) {
  if (document.body.hasAttribute('aria-busy')) return;
  const name = g.name || g.root;
  const confirmed = await confirmAction(
    'Revoke access to ' + name + '?',
    [
      'Agents using the shared server will no longer read this folder. Its open sessions close right away.',
      { code: g.root },
      'Your files, agent settings and activity history stay as they are. Automatic access stays off for this folder. To allow it again, run:',
      { code: 'tokensaver projects add "' + g.root + '"' },
    ],
    'Revoke access',
  );
  if (!confirmed) return;
  await run(async () => {
    try {
      await api.RevokeAccess(g.root);
      notify('Access to ' + name + ' revoked');
    } finally {
      await renderAccess();
    }
  });
}
// Skip a tick while an action runs so polling never races user changes.
setInterval(() => {
  if (supportsTray && !document.hidden && !document.body.hasAttribute('aria-busy')) refreshTrayStatus();
}, 5000);
click('start', startTray);

const compactTokens = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 }).format;
const number = (n) => n.toLocaleString();
function add(parent, tag, text) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  parent.append(node);
  return node;
}
function updateScope(value) {
  const scope = dropdowns.scope;
  scope.setItems(scope.items.map(item => ({
    ...item, disabled: item.value === 'project' && !root,
  })), value);
}

async function usage() {
  const area = $('usage-data');
  area.replaceChildren();
  $('incomplete').hidden = true;
  updateScope();
  $('scope-field').hidden = !root;
  $('collection').hidden = await api.AnalyticsEnabled();
  const by = $('group-by').value;
  const data = JSON.parse(await api.Breakdown($('scope').value === 'all' || !root ? '' : root, $('period').value, by));
  if (data.skipped_records || data.truncated) {
    $('incomplete').textContent = [
      data.skipped_records && data.skipped_records + ' invalid records skipped.',
      data.truncated && 'Some groups are omitted.',
    ]
      .filter(Boolean)
      .join(' ');
    $('incomplete').hidden = false;
  }
  const [total, ...tools] = data.rows;
  if (!total || !total.calls) {
    add(area, 'h2', 'No recorded calls');
    add(
      area,
      'p',
      'Try Find lines or prepare a prompt, then refresh this view. You can also choose a different period.',
    );
    return;
  }
  const delta = total.estimated_tokens_saved;
  const units = Math.abs(delta) === 1 ? 'token' : 'tokens';
  add(
    area,
    'h2',
    total.compared_calls
      ? 'About ' +
          compactTokens(Math.abs(delta)) +
          (delta < 0 ? ' extra ' + units : ' ' + units + ' saved')
      : 'No comparable data yet',
  );
  if (total.compared_calls)
    add(
      area,
      'p',
      number(Math.abs(delta)) + (delta < 0 ? ' estimated extra tokens · ' : ' estimated tokens saved · ') +
      number(total.original_bytes) +
        ' original bytes → ' +
        number(total.returned_bytes) +
        ' returned across ' +
        number(total.compared_calls) +
        (total.compared_calls === 1 ? ' comparable call.' : ' comparable calls.'),
    );
  const table = add(area, 'table');
  const head = add(add(table, 'thead'), 'tr');
  for (const name of [{ tool: 'Tool', source: 'Method', agent: 'Agent' }[by], 'Calls', 'Errors', 'Est. saved', 'Byte reduction']) add(head, 'th', name);
  const body = add(table, 'tbody');
  for (const row of [...tools, total]) {
    const tr = add(row === total ? add(table, 'tfoot') : body, 'tr');
    for (const value of [
      row === total ? 'Total' : row.label,
      number(row.calls),
      number(row.errors),
      row.compared_calls ? compactTokens(row.estimated_tokens_saved) : '—',
      row.original_bytes ? number(row.reduction_percent) + '%' : '—',
    ])
      add(tr, 'td', value);
  }
  add(
    area,
    'p',
    'Estimates use net bytes saved ÷ 4. A dash means no comparison. Negative values mean extra tokens. Session usage and billing may differ.',
  ).className = 'hint';
}
for (const id of ['scope', 'period', 'group-by']) $(id).onchange = () => run(usage);
click('refresh', usage);
// A tray shortcut must not dismiss a review dialog or interrupt a file picker.
function openPendingSection() {
  if (!pendingSection || document.body.hasAttribute('aria-busy') || document.querySelector('dialog[open]'))
    return;
  const next = pendingSection;
  pendingSection = undefined;
  if (next === 'agents') singleProject = false;
  run(() => show(next));
}
for (const dialog of all('dialog')) dialog.addEventListener('close', openPendingSection);
window.runtime.EventsOn('open-section', (next) => {
  if (!['agents', 'activity', 'tray'].includes(next)) return;
  pendingSection = next;
  openPendingSection();
});
window.addEventListener('DOMContentLoaded', () =>
  run(async () => {
    supportsTray = await api.SupportsTray();
    if (supportsTray) {
      startTray();
    } else {
      $('health').hidden = true;
      $('all-workspaces').hidden = true;
      for (const tab of all('[data-panel="tray"]')) tab.hidden = true;
      document.querySelector('#onboarding h2').textContent = 'Connect a project';
      document.querySelector('#onboarding p').textContent =
        'Choose a folder and review the files your agent can access. Each agent starts its own local server.';
    }
    const initial = await api.WindowReady();
    await show(initial || 'overview');
    try {
      $('location').textContent = await api.Location();
      $('version').textContent = (await api.Version()).trim();
    } catch (error) {
      $('version').textContent = 'CLI unavailable';
      $('location').textContent = String(error);
      throw Error('Could not run the built-in CLI. ' + error);
    }
  }),
);
