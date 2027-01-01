'use strict';

let range = '7d';
const recentKey = 'recentProjects';
const maxRecent = 6;
// Accept the current format and older ones: plain strings or objects with an
// optional opaque ID. Drop anything that cannot be an absolute folder path.
function parseRecent(raw) {
  let list;
  try {
    list = JSON.parse(raw || '[]');
  } catch {
    return [];
  }
  if (!Array.isArray(list)) return [];
  const out = [];
  for (const item of list) {
    const path = typeof item === 'string' ? item : item?.path;
    if (typeof path !== 'string' || !path || path.length > 4096 || /[\r\n\0]/.test(path)) continue;
    if (!/^(\/|[A-Za-z]:[\\/]|\\\\)/.test(path) || out.some((p) => p.path === path)) continue;
    const entry = { path };
    if (typeof item?.id === 'string' && /^[0-9a-f]{16}$/.test(item.id)) entry.id = item.id;
    out.push(entry);
    if (out.length === maxRecent) break;
  }
  return out;
}
let recent = [];
try {
  recent = parseRecent(localStorage.getItem(recentKey));
} catch {}
function saveRecent() {
  try {
    if (recent.length) localStorage.setItem(recentKey, JSON.stringify(recent));
    else localStorage.removeItem(recentKey);
  } catch {
    notify('Folder history is available in this session only.');
  }
}
async function rememberProject(path) {
  const id = await api.ProjectID(path).catch(() => '');
  const entry = id ? { path, id } : { path };
  recent = [entry, ...recent.filter((p) => p.path !== path)].slice(0, maxRecent);
  saveRecent();
}
// Forgetting only edits this list. Files, agent settings, analytics and
// shared-server access are unchanged.
function forgetFolder(path) {
  recent = recent.filter((p) => p.path !== path);
  saveRecent();
  renderFolderFields();
  notify('Removed ' + folderName(path) + ' from recent folders. Files and settings are unchanged.');
  if (page === 'overview') run(renderDashboard);
}
function clearRecent() {
  recent = [];
  saveRecent();
  renderFolderFields();
  notify('Recent folders cleared. Files and settings are unchanged.');
  if (page === 'overview') run(renderDashboard);
}
function clearFolder() {
  root = '';
  for (const id of ['profile', 'usage-data']) $(id).textContent = '';
  updateScope('all');
  return show(page);
}
function folderName(path) {
  return path.split(/[\\/]/).filter(Boolean).pop() || path;
}
// Keep folder names readable in folder fields.
function shortName(path) {
  return [...path].length <= 20 ? path : folderName(path);
}
// Older events may have only an opaque ID. Folder details are optional.
function folderDetails(id, lookup) {
  const path = recent.find(item => item.id === id)?.path || lookup.paths?.[id];
  return path || lookup.names?.[id] || '';
}
function action(parent, label, fn) {
  const b = add(parent, 'button', label);
  b.onclick = () => run(fn);
  return b;
}
async function selectRecent(path) {
  let resolved;
  try {
    resolved = await api.Project(path);
  } catch {
    throw Error(folderName(path) + ' is no longer available at ' + path + '. Choose × next to it to forget it.');
  }
  await setProject(resolved);
}
function folderLabel(path) {
  const name = shortName(path);
  return recent.some(item => item.path !== path && shortName(item.path) === name)
    ? path.split(/[\\/]/).slice(-2).join('/')
    : name;
}
function iconButton(parent, iconName, label, fn) {
  const b = add(parent, 'button');
  b.type = 'button';
  b.className = 'icon-button';
  b.append(icon(iconName));
  b.setAttribute('aria-label', label);
  b.title = label;
  b.onclick = fn;
  return b;
}
// One folder is shared by One project, Project profile and Tools. Every
// field shows the same choice, so changing it in one place changes all.
function renderFolderFields() {
  for (const slot of all('[data-folder-field]')) {
    slot.replaceChildren();
    const row = add(slot, 'div');
    row.className = 'folder-row';
    const chip = add(row, 'span');
    chip.className = 'folder-chip';
    chip.append(icon('folder'));
    add(chip, 'span', root ? folderLabel(root) : 'No folder selected');
    chip.title = root;
    chip.classList.toggle('empty', !root);
    if (root) iconButton(chip, 'close', 'Clear selected folder', () => run(clearFolder)).classList.add('chip-clear');
    const choose = action(row, root ? 'Change…' : 'Choose folder…', async () => setProject(await api.ChooseProject()));
    choose.className = root ? 'secondary' : 'primary';
    const manual = add(row, 'button', 'Enter path');
    manual.type = 'button';
    manual.className = 'link';
    manual.onclick = () => $('path-dialog').showModal();
    const others = recent.filter(item => item.path !== root);
    if (!others.length) continue;
    const shortcuts = add(slot, 'div');
    shortcuts.className = 'folder-recent';
    add(shortcuts, 'small', 'Recent');
    for (const { path } of others) {
      const item = add(shortcuts, 'span');
      item.className = 'recent-item';
      const b = action(item, folderLabel(path), () => selectRecent(path));
      b.title = path;
      b.className = 'recent-open';
      iconButton(item, 'close', 'Forget ' + folderName(path) + ' from recent folders', () => forgetFolder(path));
    }
    const clear = add(shortcuts, 'button', 'Clear history');
    clear.type = 'button';
    clear.className = 'link clear-recent';
    clear.title = 'Forget every recent folder. Files and settings are unchanged.';
    clear.onclick = clearRecent;
  }
  syncFolderControls();
}
// Actions that read project files stay off until a folder is chosen.
function syncFolderControls() {
  for (const node of all('#draft button.primary, #find button.primary, #pick, #setup-profile'))
    node.disabled = !root;
}
click('health', () => show('tray'));
for (const b of all('[data-go]'))
  b.onclick = () =>
    run(() => {
      if (b.dataset.go === 'agents') $('agent-search').value = '';
      return show(b.dataset.go);
    });

for (const b of all('[data-range]'))
  b.onclick = () =>
    run(async () => {
      range = b.dataset.range;
      await renderDashboard();
    });
click('reload', renderDashboard);
click('more', () => {
  if (page !== 'activity') return show('activity');
  updateScope('all');
  return show('usage');
});

let agentFilter = '';
let methodFilter = '';
let revision = '';
let checkingActivity = false;

// Refresh only while nothing is open, being typed in or inspected.
function pollIdle(pages) {
  return !document.hidden && !document.body.hasAttribute('aria-busy') &&
    !document.querySelector('dialog[open], .choice-menu, .chart-card:not([hidden]), .driver-popover') &&
    !document.activeElement?.matches('input, textarea') && pages.includes(page);
}
// Poll file metadata only.
setInterval(async () => {
  const pages = ['overview', 'activity'];
  if (checkingActivity || !pollIdle(pages)) return;
  checkingActivity = true;
  try {
    const next = await api.ActivityRevision();
    if (next && next !== revision && pollIdle(pages)) await run(renderDashboard);
  } catch (error) {
    report(error);
  } finally {
    checkingActivity = false;
  }
}, 5000);

// The shared-server poll in app.js reads connections on these pages. A page
// renders again only when a connection it shows changed since it was drawn.
const livePages = ['overview', 'activity', 'agents'];
let connections;
let liveRender = 0;
let freshLive = null;
function liveKey(details) {
  return JSON.stringify((details?.agents || []).map(a => [a.name, !!a.mcp, !!a.proxy, a.calls]));
}
function refreshLive(details, seen, view) {
  if (seen !== liveRender || view !== page || connections === undefined || !pollIdle(livePages)) return;
  if (liveKey(details) === connections) return;
  freshLive = details;
  run(page === 'agents' ? renderAgents : renderDashboard).finally(() => (freshLive = null));
}
async function liveAgents() {
  let details = freshLive;
  freshLive = null;
  if (!details && supportsTray) details = await api.TrayDetails().catch(() => null);
  const live = new Map((details?.agents || []).filter(a => a.mcp || a.proxy).map(a => [a.name, a]));
  live.key = liveKey(details);
  return live;
}
// Call once a page is drawn from live, so an older poll result is ignored.
function markLive(live) {
  connections = live.key;
  liveRender++;
}

function connectionSummary(a) {
  const routes = [a.mcp && 'MCP', a.proxy && 'proxy'].filter(Boolean).join(' + ');
  return 'Connected via ' + routes + ' · ' + number(a.calls) + (a.calls === 1 ? ' call today' : ' calls today');
}

// The menus show the filters of the report on screen. A change that cannot
// run now is undone, so a menu never shows a filter the report did not use.
function changeFilters() {
  const agent = $('agent-filter').value;
  const method = $('source-filter').value;
  if (document.body.hasAttribute('aria-busy')) return syncFilters();
  return run(async () => {
    agentFilter = agent;
    methodFilter = method;
    await renderDashboard();
  });
}
$('agent-filter').onchange = $('source-filter').onchange = changeFilters;
function syncFilters() {
  for (const [id, value] of [['agent-filter', agentFilter], ['source-filter', methodFilter]])
    dropdowns[id].setItems(dropdowns[id].items, value);
}
function updateAgentFilter(rows) {
  const choices = rows.map(({ label }) => ({ label, value: label }));
  if (agentFilter && !choices.some(item => item.value === agentFilter))
    choices.push({ label: agentFilter, value: agentFilter });
  dropdowns['agent-filter'].setItems([{ label: 'All agents', value: '' }, ...choices], agentFilter);
}
function viewAgent(label) {
  agentFilter = label || '';
  methodFilter = '';
  return show('activity');
}

// A page that was just opened starts empty. A refresh keeps the current
// content until the new content is ready, so it does not flash.
function clearDashboard() {
  for (const id of ['metrics', 'onboarding', 'first-call', 'warnings', 'events']) $(id).hidden = true;
  for (const id of ['agent-summary', 'event-list']) $(id).replaceChildren();
}
async function renderDashboard() {
  const full = page === 'activity';
  const method = methodFilter;
  for (const b of all('[data-range]')) b.setAttribute('aria-pressed', String(range === b.dataset.range));
  if (drawn !== page) {
    $('summary').hidden = full;
    clearDashboard();
    $('event-title').textContent = full ? 'Latest 100 calls' : 'Recent activity';
    $('more').textContent = full ? 'Usage for all agents →' : 'View activity →';
  }
  const [data, enabled, live, setups] = await Promise.all([
    api.ActivityReport('', range, agentFilter, method),
    api.AnalyticsEnabled(),
    liveAgents(),
    full ? [] : agentSetups(),
  ]);
  const events = (data.recent || []).slice(0, full ? 100 : 5);
  const ids = [...new Set(events.map(event => event.project).filter(Boolean))];
  // The chart and activity list should still work if local labels are unavailable.
  const lookup = ids.length ? await api.ProjectDisplay(ids).catch(() => ({})) : {};
  revision = data.revision;
  clearDashboard();
  const warnings = [];
  const unknown = data.agents.find(a => a.label === 'Unattributed');
  if (unknown && agentFilter && agentFilter !== 'Unattributed' && !data.totals.calls)
    warnings.push(number(unknown.calls) + (unknown.calls === 1 ? ' call has' : ' calls have') +
      ' no recorded agent. Select Unattributed to see ' + (unknown.calls === 1 ? 'it.' : 'them.'));
  $('warnings').classList.toggle('informational', enabled && !data.skipped_records);
  if (!enabled) warnings.push('Recording is off. Only historical calls are shown.');
  if (data.skipped_records) warnings.push(number(data.skipped_records) + ' invalid records skipped.');
  $('warnings').textContent = warnings.join(' ');
  $('warnings').hidden = !warnings.length;
  updateAgentFilter(data.agents);
  syncFilters();
  renderMetrics(data);
  if (!full) renderAgentSummary(data.totals.calls, setups, live);
  $('events').hidden = false;
  const list = $('event-list');
  for (const event of events) {
    const row = add(list, 'div');
    row.className = 'event line';
    const detail = add(row, 'div');
    detail.className = 'event-detail';
    const tool = add(detail, 'span', event.tool + (event.filter ? ' · ' + event.filter : ''));
    const folder = folderDetails(event.project, lookup);
    tool.title = folder ? tool.textContent + '\n' + folder : tool.textContent;
    add(detail, 'small', event.agent + (event.source === 'Unknown' ? '' : ' · ' + event.source));
    add(row, 'small', event.failed ? 'Failed' : event.cache === 'hit' ? 'Cache hit' : 'OK').className =
      event.failed ? 'failure' : '';
    const delta = event.estimated_tokens_saved;
    add(
      row,
      'small',
      event.compared_calls ? '≈ ' + number(Math.abs(delta)) + (delta < 0 ? ' extra' : ' saved') : '—',
    ).title = 'Estimated output tokens';
    add(row, 'small', event.date);
  }
  if (!list.childElementCount) {
    const active = live.get(agentFilter);
    let message = 'No activity in this period. Try a longer period or run a TokenSaver tool.';
    if (!enabled) message = 'Recording is off. Only historical activity can appear here.';
    else if (method) message = 'No matching activity for this method. Try All methods or a longer period.';
    else if (active?.mcp) message = agentFilter + ' is connected via MCP. Ask it to use TokenSaver to read a file. Built-in reads do not appear here.';
    else if (active?.proxy) message = agentFilter + ' has a proxy connection. No forwarded requests were recorded for this agent in this period.';
    else if (agentFilter) message = 'No calls attributed to ' + agentFilter + ' in this period. Check your setup in Agents or try All agents.';
    add(list, 'p', message).className = 'empty';
  }
  drawn = page;
  markLive(live);
}

// User-wide entries come from Agents(''). Project entries come only from
// folders the user chose, so one folder's setup is never shown as global.
async function agentSetups() {
  const folders = [...new Set([root, ...recent.map((item) => item.path)].filter(Boolean))];
  const [items, setups] = await Promise.all([
    summaryAgents(''),
    folders.length ? api.ProjectSetups(folders) : [],
  ]);
  for (const a of items) {
    a.folders = setups.filter((f) => !f.missing && f.agents.includes(a.id));
    a.anywhere = a.configured || a.folders.length > 0;
  }
  return items;
}
function setupStatus(a) {
  if (a.configured) return 'In user settings';
  if (a.folders.length === 1) return 'Set up for ' + a.folders[0].name;
  if (a.folders.length) return 'Set up for ' + a.folders.length + ' folders';
  return a.detected ? 'No entry found' : 'Not detected';
}
function renderAgentSummary(calls, items, live) {
  items.sort(
    (a, b) =>
      Number(live.has(b.label)) - Number(live.has(a.label)) ||
      Number(b.configured) - Number(a.configured) ||
      Number(b.anywhere) - Number(a.anywhere) ||
      Number(b.detected) - Number(a.detected),
  );
  const area = $('agent-summary');
  area.replaceChildren();
  for (const a of items.filter((a) => a.detected || a.anywhere || live.has(a.label)).slice(0, 3)) {
    const row = action(area, '', () => viewAgent(a.label));
    row.setAttribute('aria-label', 'View activity for ' + a.name);
    row.className = 'agent-shortcut';
    row.dataset.client = a.id;
    row.append(agentMark(a.id));
    const detail = add(row, 'span');
    add(detail, 'strong', a.name);
    const active = live.get(a.label);
    if (!active?.mcp || a.anywhere) {
      const status = add(detail, 'small', 'MCP · ' + setupStatus(a));
      status.className = a.anywhere ? 'configured' : '';
      if (a.folders.length) status.title = a.folders.map((f) => f.path).join('\n');
    }
    if (active) add(detail, 'small', connectionSummary(active));
  }
  if (!area.childElementCount)
    add(area, 'p', 'No local agents detected. Manual profiles are available.').className = 'empty';
  const first = items.find((a) => a.anywhere);
  $('onboarding').hidden = !!agentFilter || !!methodFilter || !!first || !!calls || live.size > 0;
  $('first-call').hidden = !!agentFilter || !!methodFilter || !first || !!calls;
  if (!first) return;
  const folder = first.configured ? null : first.folders[0];
  $('first-hint').textContent = folder
    ? first.name + ' is set up for ' + folder.name + '. Open that folder in ' + first.name + ' and try a prompt to check the connection.'
    : first.name + ' has a TokenSaver entry in your user settings. Try a prompt to check the connection.';
  $('overview-try').textContent = 'How to use ' + first.name;
  click('overview-try', async () => {
    if (!folder) return reviewAgent(first, '');
    const list = await api.Agents(folder.path);
    const item = list.find((a) => a.id === first.id);
    return reviewAgent(item, folder.path);
  });
}
