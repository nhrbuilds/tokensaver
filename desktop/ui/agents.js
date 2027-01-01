'use strict';

// Global setup follows the agent's workspace. A folder chosen for Tools never
// switches setup to single-folder access.
let singleProject = false;
const markTypes = {
  'minimax-code': 'svg',
  opencode: 'svg',
  vibe: 'svg',
  copilot: 'svg',
  cline: 'svg',
  windsurf: 'svg',
  cursor: 'svg',
  kiro: 'ico',
  devin: 'svg',
  zed: 'svg',
  'qwen-code': 'svg',
};
function agentMark(id) {
  if (id === 'cline-vscode') id = 'cline';
  const mark = document.createElement('span');
  mark.className = 'agent-mark mark-' + id;
  const image = add(mark, 'img');
  image.alt = '';
  image.src = 'brands/' + id + '.' + (markTypes[id] || 'png');
  if (id === 'opencode') {
    image.className = 'light';
    const dark = add(mark, 'img');
    dark.className = 'dark';
    dark.alt = '';
    dark.src = 'brands/opencode-dark.svg';
  }
  return mark;
}
function profileFormat(id) {
  return id === 'codex' || id === 'vibe' ? 'TOML' : 'JSON';
}
function statusOf(a) {
  if (a.configured) return a.scope === 'project' ? 'MCP configured for this folder' : 'MCP in user settings';
  if (a.folders?.length) return a.folders.length === 1 ? 'Set up for ' + a.folders[0].name : 'Set up for ' + a.folders.length + ' folders';
  return a.detected ? 'Detected' : 'Not detected';
}

async function summaryAgents(path) {
  const list = await api.Agents(path);
  populateAgents(list);
  return list;
}

function showAgentTest(a, path, message = '') {
  const dialog = $('enable-dialog');
  $('agent-setup').hidden = true;
  $('save-instead').hidden = true;
  $('setup-error').hidden = true;
  $('agent-test').hidden = false;
  $('enable').hidden = true;
  $('try-agent').hidden = true;
  $('agent-usage').hidden = false;
  click('agent-usage', () => {
    dialog.close();
    return viewAgent(a.label);
  });
  dialog.querySelector('.cancel').textContent = 'Close';
  $('saved-agent').hidden = !message;
  $('saved-agent').textContent = message;
  $('existing-settings').hidden = !a.configured || !a.path;
  $('existing-settings').textContent = (a.scope === 'project' ? 'Project settings: ' : 'User settings: ') + a.path;
  $('ask-agent').textContent = 'Ask ' + a.name;
  $('copy-prompt').querySelector('span').textContent = 'Copy prompt';

  const steps = $('agent-restart');
  steps.replaceChildren();
  if (supportsTray && (!path || (a.configured && a.scope === 'user')))
    add(steps, 'li', 'Keep the shared server running. TokenSaver shows it in the system tray.');
  const folder = path && a.scope === 'project' ? folderName(path) : 'your project folder';
  add(steps, 'li', (message ? 'Restart ' + a.name + ', then open ' : 'Open ') + folder + ' in ' + a.name + ' on this computer.');
  if (a.id === 'minimax-code') add(steps, 'li', 'In the terminal client, check /mcp for tokensaver.');
  if (a.id === 'claude') add(steps, 'li', 'Check for tokensaver with /mcp in Claude Code.');
  add(steps, 'li', 'Start a local chat. Cloud sessions can’t reach your local MCP server. Approve TokenSaver if asked and paste this prompt.');
  if (!dialog.open) dialog.showModal();
  else $('copy-prompt').focus();
  dialog.scrollTop = 0;
}

click('copy-prompt', async () => {
  await api.Copy($('agent-prompt').innerText);
  $('copy-prompt').querySelector('span').textContent = 'Copied';
});

let currentReview;
$('enable-dialog').addEventListener('close', () => {
  if (currentReview) api.CancelConfig(currentReview.id).catch(report);
  currentReview = null;
});
function setupAction(fn) {
  return () =>
    run(async () => {
      $('setup-error').hidden = true;
      try {
        await fn();
      } catch (error) {
        $('setup-error').textContent = String(error);
        $('setup-error').hidden = false;
        $('setup-error').scrollIntoView({ block: 'nearest' });
      }
    });
}

async function reviewAgent(item, path, mode = 'standard', fromProfile = false) {
  const dialog = $('enable-dialog');
  $('agent-title').replaceChildren(agentMark(item.id), document.createTextNode(item.name));
  $('setup-error').hidden = true;
  if (item.configured && !fromProfile) return showAgentTest(item, path);

  const review = await api.ReviewConfig(path, item.id, mode);
  currentReview = review;
  const a = review.agent;
  if (a.configured && !fromProfile) return showAgentTest(a, path);
  $('agent-snippet').textContent = review.profile;
  $('saved-agent').hidden = true;
  $('agent-setup').hidden = false;
  $('agent-test').hidden = true;
  $('agent-usage').hidden = true;
  $('permission').textContent = path
    ? a.name + ' can read files in ' + path + ', including private files. Shell and cache are off.'
    : a.id === 'claude-desktop'
      ? 'Claude Desktop can read files in the workspace it reports or a registered folder.'
      : 'The shared server lets ' + a.name + ' read files in each workspace you open, including private files. Shell and cache are off.';
  if (path && ['minimax-code', 'claude'].includes(a.id))
    $('permission').textContent += ' MiniMax Code and Claude Code share this folder’s .mcp.json.';
  $('copy-label').textContent = 'Copy';
  $('config-preview').open = false;
  $('try-agent').onclick = () => showAgentTest(a, path);
  $('change-folder').onclick = setupAction(async () => {
    const file = await api.ChooseConfigFolder(review.id);
    if (file && currentReview === review) {
      review.exportPath = file;
      $('config-path').textContent = file;
    }
  });

  function present(exporting) {
    $('setup-error').hidden = true;
    $('snippet-kind').textContent = profileFormat(a.id) + (exporting ? ' profile' : ' settings entry');
    $('config-path').textContent = exporting ? review.exportPath : a.path;
    $('change-folder').hidden = !exporting;
    $('save-instead').hidden = !a.canEnable;
    $('save-instead').textContent = exporting ? 'Back to setup' : 'Save a copy…';
    $('save-instead').onclick = () => present(!exporting);
    $('enable').hidden = false;
    $('try-agent').hidden = true;
    dialog.querySelector('.cancel').textContent = 'Cancel';
    if (exporting) {
      $('setup-method').textContent = 'Save a profile file';
      $('config-details').textContent = a.configured
        ? 'An entry already exists. This saves a separate file and leaves it unchanged.'
        : 'This creates a separate file. Import it or merge the entry in your agent to finish setup.';
      $('after-setup').textContent = a.canEnable ? 'Existing files are never overwritten.' : a.detail;
      $('enable').textContent = 'Save file';
      $('enable').onclick = setupAction(async () => {
        const file = await api.SaveConfigFile(review.id);
        if (currentReview !== review) return;
        $('setup-method').textContent = 'Profile saved';
        $('config-path').textContent = file;
        $('config-details').textContent = 'The file is ready. Your agent settings have not changed.';
        $('after-setup').textContent = path
          ? a.guide
          : a.canEnable
            ? 'Import this profile in your agent’s MCP settings.'
            : a.detail;
        $('enable').hidden = true;
        $('change-folder').hidden = true;
        $('save-instead').hidden = true;
        $('try-agent').hidden = false;
        dialog.querySelector('.cancel').textContent = 'Close';
        dialog.scrollTop = 0;
      });
    } else {
      $('setup-method').textContent = a.installer
        ? 'Connect using Claude Code'
        : a.existing
          ? 'Update settings'
          : 'Create settings file';
      const action = a.existing
        ? 'TokenSaver will back up the file and add one MCP entry.'
        : 'TokenSaver will create this file and any missing settings folders.';
      $('config-details').textContent = a.installer
        ? 'Claude Code will add TokenSaver to your user settings using its own MCP command.'
        : (a.scope === 'project'
            ? 'This file may be tracked by version control. '
            : 'This changes your user settings. ') + action;
      $('after-setup').textContent = a.installer
        ? 'TokenSaver will use ' + a.installer + '. Restart Claude Code after saving.'
        : 'Restart ' + a.name + ' after saving to load the new tools.';
      $('enable').textContent = a.installer
        ? 'Connect Claude Code'
        : a.existing
          ? 'Update settings'
          : 'Create file';
      $('enable').onclick = setupAction(async () => {
        const message = await api.ConfirmConfig(review.id);
        if (currentReview !== review) return;
        currentReview = null;
        a.configured = true;
        showAgentTest(a, path, message);
        if (page === 'agents') await renderAgents();
        if (page === 'overview') await renderDashboard();
      });
    }
    dialog.scrollTop = 0;
  }
  present(!a.canEnable);
  dialog.showModal();
  dialog.scrollTop = 0;
  $('agent-snippet').scrollTop = 0;
}
function reviewSelectedAgent(id, mode) {
  return reviewAgent({ id, name: agents.get(id).name }, root, mode, true);
}
click('setup-profile', () =>
  reviewSelectedAgent($('agent').value, $('tools').value === 'batch' ? 'batch' : 'standard'),
);

async function renderAgents() {
  const list = $('agent-list');
  const needsFolder = singleProject && !root;
  const path = singleProject ? root : '';
  $('one-project').setAttribute('aria-pressed', String(singleProject));
  $('all-workspaces').setAttribute('aria-pressed', String(!singleProject));
  $('select-folder').hidden = !singleProject;
  $('rescan').hidden = needsFolder;
  $('agent-search').hidden = needsFolder;
  $('agent-steps').hidden = needsFolder;
  $('manual-profile').hidden = !path;
  // A refresh keeps the current rows until the new ones are ready.
  if (needsFolder || drawn !== page) {
    $('agent-empty').hidden = true;
    list.hidden = needsFolder;
    list.replaceChildren();
  }
  $('scope-help').textContent = needsFolder
    ? 'Choose the project your agent should read. Then find your agent and review its access.'
    : path
      ? 'Your agent starts TokenSaver directly for this folder. Open the same project in your agent.'
      : 'Choose the agent you use. It reads the folder it opens through the shared server, so keep TokenSaver running.';
  if (needsFolder) {
    connections = undefined;
    return;
  }
  const [items, live] = await Promise.all([path ? api.Agents(path) : agentSetups(), liveAgents()]);
  populateAgents(items);
  items.sort(
    (a, b) =>
      Number(b.configured) - Number(a.configured) ||
      Number(Boolean(b.folders?.length)) - Number(Boolean(a.folders?.length)) ||
      Number(b.detected) - Number(a.detected) ||
      a.name.localeCompare(b.name),
  );
  list.hidden = false;
  list.replaceChildren();
  let group = '';
  for (const a of items) {
    const heading = a.detected || a.configured || a.folders?.length ? 'On this device' : 'Other clients';
    if (group !== heading) {
      group = heading;
      add(list, 'h3', group).className = 'client-heading';
    }
    const row = add(list, 'div');
    row.className = 'line agent-row';
    row.dataset.client = a.id;
    row.append(agentMark(a.id));
    const content = add(row, 'div');
    add(content, 'strong', a.name);
    const connection = live.get(a.label);
    add(content, 'span', statusOf(a)).className = a.configured || a.folders?.length ? 'configured' : 'state';
    if (a.path) row.title = a.path;
    if (a.configured) {
      if (!connection?.mcp) add(content, 'p', 'No live MCP session detected. Reopen the agent and try a sample prompt.');
    } else if (a.folders?.length) {
      const names = a.folders.map((f) => f.name).join(', ');
      const note = add(content, 'p', 'Set up only for ' + names + '. Choose One project to review it, or set up here for every workspace.');
      note.title = a.folders.map((f) => f.path).join('\n');
    } else if (a.canEnable) {
      add(content, 'p', 'Review and save ' + (a.scope === 'user' ? 'user' : 'project') + ' settings.');
    } else {
      const manual =
        a.id === 'claude' && supportsTray && !path
          ? 'Save a profile or choose One project for guided setup.'
          : 'Save a profile to import in your agent.';
      add(content, 'p', manual);
    }
    if (connection) add(content, 'p', connectionSummary(connection));
    if (a.hook) addHookStatus(content, a.hook);
    const label = a.configured ? 'How to use' : a.canEnable ? 'Set up…' : 'Save profile…';
    const button = action(row, label, () => reviewAgent(a, path));
    button.className = 'secondary';
    button.setAttribute('aria-label', label + ' · ' + a.name);
  }
  filterAgents();
  drawn = page;
  markLive(live);
}
// The command hook rewrites shell commands. It is reported apart from the MCP
// entry, which gives the agent TokenSaver's tools.
const hookStates = {
  installed: 'Command hook installed',
  other: 'Command hook uses another binary',
  stale: 'Command hook is stale',
  none: 'No command hook',
  unreadable: 'Command hook status unknown',
};
function addHookStatus(parent, hook) {
  if (hook.status === 'none') return;
  const label = hookStates[hook.status] || 'Command hook';
  const note = add(parent, 'p', label + (hook.repair ? '. Run ' + hook.repair + ' with the current CLI to repair the path.' : ''));
  if (hook.status === 'stale') note.className = 'failure';
  note.title = hook.detail + '\n' + hook.path;
}
function filterAgents() {
  const query = $('agent-search').value.trim().toLowerCase();
  const list = $('agent-list');
  let group;
  let matches = 0;
  for (const row of list.children) {
    if (!row.dataset.client) {
      group = row;
      group.hidden = true;
      continue;
    }
    row.hidden = !row.querySelector('strong').textContent.toLowerCase().includes(query);
    if (!row.hidden) {
      group.hidden = false;
      matches++;
    }
  }
  list.hidden = matches === 0;
  $('agent-empty').hidden = matches > 0;
}
$('agent-search').oninput = filterAgents;
click('all-workspaces', () => {
  singleProject = false;
  return show('agents');
});
click('one-project', () => {
  singleProject = true;
  return show('agents');
});
click('rescan', renderAgents);
