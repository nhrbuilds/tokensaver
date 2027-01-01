async function smoke(project, other) {
  const node = (id) => document.getElementById(id);
  const assert = (ok, text) => {
    if (!ok) throw new Error(text);
  };
  const pick = async (id, value) => {
    node(id).scrollIntoView({block:'nearest'});
    await click('#' + id);
    const menu = node(id + '-options');
    assert(menu && menu.getAttribute('role') === 'listbox', 'list missing for ' + id);
    const box = menu.getBoundingClientRect();
    assert(box.top >= 0 && box.left >= 0 && box.bottom <= innerHeight && box.right <= innerWidth,
      id + ' options outside window');
    await click('#' + menu.id + ' [data-value="' + value + '"]');
    assert(!menu.isConnected && node(id).value === value, 'choice failed for ' + id);
  };
  const checkPair = (field, action) => {
    const a = node(field).getBoundingClientRect();
    const b = node(action).getBoundingClientRect();
    assert(a.width && b.width && Math.abs(a.top - b.top) < 1 && a.height === b.height,
      field + ' and ' + action + ' must line up');
    assert(b.left >= a.right && b.right <= window.innerWidth, action + ' outside its row');
  };
  const checkRow = (selector) => {
    const boxes = [...document.querySelectorAll(selector)].filter(n=>n.offsetWidth).map(n=>n.getBoundingClientRect());
    assert(boxes.length >= 2, 'missing toolbar controls in ' + selector);
    boxes.forEach((box,i) => {
      assert(Math.abs(box.top-boxes[0].top)<1 && Math.abs(box.height-boxes[0].height)<1,
        'toolbar alignment changed for ' + selector);
      assert((!i || box.left >= boxes[i-1].right) && box.right <= window.innerWidth, 'toolbar overflow in ' + selector);
    });
  };
  const checkChartBar = () => checkRow('#agent-filter, #source-filter, #dashboard .period, #reload');
  const checkTab = () => {
    const tab = document.querySelector('.panel-tabs:not([hidden]) [aria-current]');
    assert(tab && tab.offsetHeight >= 30 && tab.offsetHeight <= 34, 'unexpected tab height');
    const style = getComputedStyle(tab);
    assert(parseFloat(style.paddingLeft) >= 12 && parseFloat(style.paddingRight) >= 12,
      'tab labels need side padding');
  };
  const idle = async () => {
    do {
      await new Promise((resolve) => setTimeout(resolve, 30));
    } while (document.body.hasAttribute('aria-busy'));
    assert(node('error').hidden, node('error').innerText);
    for (const button of document.querySelectorAll('button')) {
      if (!button.offsetWidth || !/[a-z]/i.test(button.innerText) || button.closest('.driver-popover')) continue;
      const style = getComputedStyle(button);
      assert(Math.min(parseFloat(style.paddingLeft), parseFloat(style.paddingRight)) >= 8,
        'missing horizontal padding on ' + (button.id || button.innerText));
    }
  };
  // Submit a path that must be rejected, then dismiss the expected error.
  const rejectPath = async (value) => {
    await click('[data-folder-field]:not([hidden]) .link');
    node('path').value = value;
    node('path-form').querySelector('.primary').click();
    do {
      await new Promise((resolve) => setTimeout(resolve, 30));
    } while (document.body.hasAttribute('aria-busy'));
    assert(!node('error').hidden, 'invalid path accepted: ' + value);
    node('error').querySelector('button').click();
  };
  const noOverflow = (what) => {
    const scroll = document.querySelector('.scroll');
    assert(scroll.scrollWidth <= scroll.clientWidth + 1, what + ' overflows horizontally');
  };
  const click = async (selector) => {
    const target = document.querySelector(selector);
    assert(target, 'missing control: ' + selector);
    target.click();
    await idle();
  };
  try {
    await idle();
    assert(compactTokens(2500) === '2.5K' && compactTokens(1000000) === '1M', 'compact savings format');
    assert(folderDetails('missing', {}) === '', 'unknown folders should stay anonymous');
    assert(folderDetails('known', {names: {known: 'local-app'}}) === 'local-app', 'folder hint missing');
    assert(shortName('/dev/demo') === '/dev/demo' &&
      shortName('C:\\company\\projects\\blue\\store') === 'store', 'folder shortening failed');
    assert(node('version').textContent.startsWith('tokensaver '), 'CLI version missing');
    assert(!node('dashboard').hidden, 'overview dashboard not visible at startup');
    assert(!node('onboarding').hidden, 'empty onboarding missing');
    for (const id of ['projects', 'recent-folders', 'switch', 'global', 'check', 'welcome', 'browse',
      'tray-select', 'register', 'revoke', 'tray-agent', 'bridge', 'confirm'])
      assert(!node(id), 'removed control still present: ' + id);

    checkChartBar();
    for (const mode of ['light', 'dark']) {
      await click('[data-theme="' + mode + '"]');
      assert(document.documentElement.dataset.mode === mode, 'theme switch failed');
    }

    await click('#intro-tour');
    const popover = '.driver-popover';
    for (let step = 1; step <= 4; step++) {
      assert(document.querySelector(popover + ' .driver-popover-progress-text')?.innerText === step + ' of 4',
        'tour failed at step ' + step);
      assert(!node('enable-dialog').open, 'tour opened setup');
      await click(popover + '-next-btn');
    }
    assert(!document.querySelector(popover), 'tour did not finish');
    await click('#tour');
    await click(popover + '-close-btn');
    assert(!document.querySelector(popover), 'tour did not close');
    await click('[data-view="overview"]');
    await click('#setup');
    assert(node('agent-help').innerText.includes('Cloud workspaces'), 'local workspace guidance missing');
    if (!(await window.go.main.App.SupportsTray())) {
      assert(node('health').hidden && node('all-workspaces').hidden, 'unavailable tray controls');
      assert(!node('select-folder').hidden, 'project selection missing');
      await click('#select-folder .link');
      node('path').value = project;
      await click('#path-form .primary');
      await click('[data-go="connect"]');
      const profile = node('profile').textContent;
      assert(profile.includes('serve') && profile.includes('--root') && profile.includes(project),
        'direct project profile missing');
      assert(!profile.includes('--auto'), 'tray profile on a direct-only platform');
      await click('[data-view="tray"]');
      checkPair('period', 'refresh');
      assert(!node('usage').hidden && node('tray').hidden, 'wrong settings page');
      assert([...document.querySelectorAll('[data-panel="tray"]')].every((tab) => tab.hidden),
        'tray navigation still available');
      await click('[data-panel="doctor"]');
      await click('#run');
      assert(node('output').textContent.includes('ok MCP stdio session'), 'stdio check missing');
      window.runtime.EventsEmit('smoke-finished', 'PASS');
      return;
    }
    assert(!node('agents').hidden && node('select-folder').hidden, 'setup still requires a project');
    checkRow('#agents .bar .period, #agent-search, #rescan');
    const rows = document.querySelectorAll('#agent-list [data-client]');
    assert(rows.length === 20 && [...rows].some(row => row.dataset.client === 'minimax-code'), 'agent catalog missing');
    for (const picker of ['agent']) {
      const ids = new Set(Array.from(dropdowns[picker].items, (opt) => opt.value));
      assert(
        ids.size === rows.length && [...rows].every((r) => ids.has(r.dataset.client)),
        'incomplete ' + picker,
      );
    }
    const search = (query) => {
      node('agent-search').value = query;
      node('agent-search').dispatchEvent(new Event('input'));
      return [...rows].filter((row) => !row.hidden).map((row) => row.dataset.client);
    };
    assert(search('cLiNe').length === 2, 'Cline clients missing');
    assert(search('devin').join() === 'devin', 'Devin search failed');
    assert(search('unknown').length === 0 && !node('agent-empty').hidden, 'empty state missing');
    search('');
    for (const row of rows) {
      const icon = row.querySelector('img');
      assert(icon, 'icon missing: ' + row.dataset.client);
      await icon.decode();
      assert(icon.naturalWidth > 0, 'invalid icon: ' + row.dataset.client);
      await click('[data-client="' + row.dataset.client + '"] button');
      assert(
        node('enable-dialog').open && node('agent-snippet').textContent.includes('--auto'),
        'no global profile: ' + row.dataset.client,
      );
      assert(!node('agent-snippet').textContent.includes('--root'), 'global profile pinned to folder');
      await click('#enable-dialog .cancel');
    }
    // Project-only setup: every user-wide configuration is still empty.
    const summary = (id) => document.querySelector('#agent-summary [data-client="' + id + '"]');
    const agentRow = (id) => document.querySelector('#agent-list [data-client="' + id + '"]');
    await click('#one-project');
    await click('#select-folder .link');
    node('path').value = project;
    await click('#path-form .primary');
    await click('[data-client=claude] button');
    assert(node('enable').innerText === 'Create file' && node('config-path').innerText.endsWith('.mcp.json'),
      'project Claude setup missing');
    await click('#enable');
    assert(agentRow('claude')?.querySelector('.configured'), 'project Claude setup failed');
    await click('#enable-dialog .cancel');
    assert(!(await window.go.main.App.Agents('')).some((a) => a.configured), 'project setup became user-wide');
    await click('[data-view="overview"]');
    assert(node('onboarding').hidden, 'onboarding repeated after project-only setup');
    assert(!node('first-call').hidden && node('first-hint').innerText.includes('Claude Code') &&
      node('first-hint').innerText.includes(project.split(/[\\/]/).pop()), 'project setup hint missing');
    assert(summary('claude')?.innerText.includes('Set up for'), 'Claude Code project scope missing');
    assert(!/user settings/i.test(summary('claude').innerText), 'project setup shown as user-wide');
    assert(summary('minimax-code')?.innerText.includes('Set up for'), 'shared MiniMax project scope missing');
    for (const a of document.querySelectorAll('#agent-summary [data-client]:not([data-client=claude]):not([data-client=minimax-code])'))
      assert(!a.querySelector('.configured'), 'another agent inherited configuration: ' + a.dataset.client);
    await click('#overview-try');
    assert(node('agent-setup').hidden && node('existing-settings').innerText.startsWith('Project settings:') &&
      node('existing-settings').innerText.includes(project), 'usage guide used the wrong scope');
    await click('#enable-dialog .cancel');
    // A different folder must not inherit Claude Code's project setup.
    await click('[data-view="agents"]');
    await click('#one-project');
    await click('#select-folder .link');
    node('path').value = other;
    await click('#path-form .primary');
    assert(!agentRow('claude')?.querySelector('.configured'), 'other folder inherited setup: ' + document.querySelector('#select-folder .folder-chip').title + ' / ' + agentRow('claude')?.innerText);
    await click('[data-view="overview"]');
    assert(summary('claude')?.innerText.includes('Set up for'), 'changing folder hid the project setup');
    // Forgetting the folder hides its project status but keeps the file.
    await click('[data-view="brief"]');
    const forget = [...document.querySelectorAll('#brief .folder-recent .icon-button')]
      .find((b) => b.getAttribute('aria-label').includes(project.split(/[\\/]/).pop()));
    assert(forget, 'forget control missing');
    await click('#brief .chip-clear');
    assert(document.querySelector('#brief .folder-chip.empty'), 'clear folder failed');
    await click('#brief .folder-recent .icon-button[aria-label*="' + project.split(/[\\/]/).pop() + '"]');
    const stored = JSON.parse(localStorage.getItem('recentProjects') || '[]');
    assert(!stored.some((p) => p.path === project) && stored.some((p) => p.path === other), 'forget changed the wrong folder');
    await click('#brief .clear-recent');
    assert(!localStorage.getItem('recentProjects') && !document.querySelector('#brief .folder-recent'), 'history not cleared');
    await click('[data-view="overview"]');
    assert(!node('onboarding').hidden, 'forgotten folder still counted as set up');
    assert((await window.go.main.App.ProjectSetups([project]))[0].agents.includes('claude'), 'forgetting removed settings');
    await click('[data-view="agents"]');
    await click('#all-workspaces');
    await click('[data-client=claude] button');
    assert(!node('enable').hidden, 'Claude setup missing');
    if (!node('save-instead').hidden) await click('#save-instead');
    assert(node('enable').innerText==='Save file', 'export confirmation missing');
    await click('#enable');
    assert(!node('try-agent').hidden && node('setup-error').hidden, 'Claude profile not saved');
    await click('#try-agent');
    assert(node('agent-restart').innerText.includes('/mcp') &&
      node('agent-restart').innerText.includes('local chat') && !node('agent-test').hidden,
      'Claude verification instructions missing');
    await click('#enable-dialog .cancel');
    await click('[data-client=codex] button');
    await click('#enable');
    assert(agentRow('codex')?.querySelector('.configured'), 'global Codex setup failed');
    assert((await window.go.main.App.Agents('')).find((a) => a.id === 'codex').configured, 'Codex not user-wide');
    assert(!node('agent-test').hidden && node('enable-dialog').open, 'next step missing');
    await click('#enable-dialog .cancel');
    await click('[data-view="overview"]');
    assert(!node('first-call').hidden, 'no direction after setup');
    const shortcut = document.querySelector('#agent-summary button');
    const spacing = getComputedStyle(shortcut);
    assert(parseFloat(spacing.paddingLeft) >= 10 && parseFloat(spacing.paddingRight) >= 10,
      'agent hover targets need horizontal padding');
    await click('#agent-summary button');
    assert(node('agent-filter').value && !node('summary').offsetWidth, 'agent activity shortcut failed');
    await click('[data-view="overview"]');
    await pick('agent-filter', '');
    await click('#overview-try');
    assert(node('agent-setup').hidden && node('agent-prompt').innerText.includes('README.md'),
      'configured agent should have a test prompt');
    await click('#agent-usage');
    assert(!node('event-list').hidden && !node('enable-dialog').open, 'usage shortcut failed');
    // Tools and Usage work without a folder until one is needed.
    await click('[data-view="brief"]');
    assert(document.querySelector('#draft button.primary').disabled &&
      document.querySelector('#brief .folder-chip.empty'), 'Tools should wait for a folder');
    await click('[data-view="tray"]');
    await click('[data-panel="usage"]');
    assert(node('scope-field').hidden, 'project scope shown without a folder');
    await click('[data-view="agents"]');
    await click('#one-project');
    assert(!node('select-folder').hidden && node('agent-list').hidden, 'One project needs a folder first');
    await click('#select-folder .link');
    assert(node('path-dialog').open, 'manual path dialog did not open');
    node('path').value = project;
    await click('#path-form .primary');
    assert(!node('agents').hidden && !node('agent-list').hidden, 'project selection did not open Agents');
    assert(document.querySelector('#select-folder .folder-chip').title === project, 'folder chip missing');
    await rejectPath('relative/path');
    assert(document.querySelector('#select-folder .folder-chip').title === project, 'invalid path replaced folder');
    await click('[data-go="connect"]');
    assert(!node('connect').hidden, 'manual profile page missing');
    await click('#setup-profile');
    assert(node('enable-dialog').open && node('config-path').innerText.length,'profile review missing');
    await click('#enable-dialog .cancel');
    assert(node('profile').textContent.includes('[mcp_servers.tokensaver]'), 'Codex profile missing');
    assert(node('profile').textContent.includes(JSON.stringify(project).slice(1, -1)), 'wrong project');

    for (const {
      dataset: { client: agent },
    } of rows) {
      await pick('agent', agent);
      await idle();
      if (agent !== 'codex' && agent !== 'vibe') JSON.parse(node('profile').textContent);
      assert(node('destination').textContent.length, 'missing setup instructions for ' + agent);
      assert(node('profile').textContent.includes('--no-cache'), 'unrestricted profile');
    }
    await pick('tools', 'batch');
    await idle();
    assert(node('profile').textContent.includes('--batch-only'), 'batch settings missing');

    await click('[data-view="agents"]');
    assert(!node('agent-list').hidden, 'agent list missing');
    await click('[data-view="brief"]');
    assert(!node('brief').hidden, 'Tools page missing');
    assert(!document.querySelector('#draft button.primary').disabled &&
      document.querySelector('#brief .folder-chip').title === project, 'Tools did not share the folder');
    await click('[data-panel="read"]');
    checkTab();
    checkPair('file', 'pick');
    node('file').value = 'go.mod';
    node('match').value = 'go 1.';
    await click('#find button.primary');
    assert(node('output').textContent.trim() === '3: go 1.26.0', 'numbered match changed');

    await click('[data-view="brief"]');
    node('task').value = 'Which Go version does go.mod require?';
    await click('#draft button');
    assert(node('output').textContent.includes('go 1.26.0'), 'missing evidence');

    // Read and prompt calls above are recorded by the local analytics pipeline.
    // Check the live dashboard before any later tray or diagnostics calls can add events.
    await click('[data-view="overview"]');
    // Choosing a folder leaves the agent filter alone. Show every agent again.
    await pick('agent-filter', '');
    assert(!node('dashboard').hidden, 'activity dashboard missing');
    assert(!node('metrics').hidden && /\d/.test(node('metrics').textContent), 'analytics metrics missing');
    checkChartBar();
    const canvas = document.querySelector('#metrics canvas');
    assert(canvas && canvas.width > 100 && !canvas.title, 'Chart.js canvas missing');
    canvas.focus();
    canvas.dispatchEvent(new KeyboardEvent('keydown', {key:'ArrowLeft'}));
    const card = document.querySelector('.chart-card');
    assert(!card.hidden && card.innerText.includes('Cache hits'), 'chart details missing');
    canvas.dispatchEvent(new KeyboardEvent('keydown', {key:'Escape'}));
    assert(card.hidden, 'chart details did not close');
    await click('[data-metric="calls"]');
    assert(canvas.getAttribute('aria-label').includes('Tool calls'), 'metric did not change');
    await click('[data-range="30d"]');
    await click('#agent-filter');
    node('agent-filter').dispatchEvent(new KeyboardEvent('keydown', {key:'Escape'}));
    assert(!node('agent-filter-options'), 'Escape did not dismiss the dropdown');
    assert(dropdowns['agent-filter'].items.length >= 2, 'no agent filter');
    const events = node('event-list').textContent;
    assert(document.querySelector('#event-list .event-detail span').title.includes(project),
      'activity tooltip did not include the selected folder');
    assert(!events.includes('Unlinked project'), 'placeholder project visible');
    assert(events.trim().length > 0, 'recent analytics events missing');
    assert(
      /read|line/i.test(events) && /brief|prompt/i.test(events),
      'read and prompt calls missing from analytics',
    );
    await click('[data-range="all"]');
    assert(!node('metrics').hidden && node('metrics').textContent.trim(), 'all time analytics missing');
    await click('[data-range="24h"]');
    assert(node('metrics').innerText.includes('Tool calls'), 'today missing');
    await click('[data-view="activity"]');
    checkChartBar();
    assert(document.querySelector('#metrics canvas') && !node('metrics').hidden, 'activity chart missing');
    assert(node('event-list').innerText.includes('brief'), 'activity list missing');
    await pick('source-filter', 'CLI');
    assert(node('event-list').innerText.includes('Unattributed · CLI'), 'CLI source missing');
    await pick('source-filter', 'Proxy');
    assert(node('metrics').hidden && !node('event-list').innerText.includes('brief'), 'CLI calls leaked into proxy results');
    await pick('source-filter', '');
    await click('#more');
    checkPair('period', 'refresh');
    await pick('period', 'all');
    assert(!node('scope-field').hidden, 'project scope missing after choosing a folder');
    await pick('scope', 'all');
    assert(node('usage-data').innerText.includes('brief'), 'detailed usage missing');
    await pick('group-by', 'source');
    assert(node('usage-data').innerText.includes('CLI'), 'grouping by method failed');
    await pick('group-by', 'agent');
    assert(node('usage-data').innerText.includes('Unattributed'), 'missing anonymous calls');
    await pick('group-by', 'tool');
    await click('[data-view="overview"]');
    assert(!document.querySelector('header [data-folder-field], header .folder-chip'), 'header has folder controls');
    assert(node('task').value.includes('go.mod') && node('file').value === 'go.mod',
      'changing pages cleared a Tools draft');
    await click('[data-view="activity"]');
    await click('#more');
    assert(node('scope').value === 'all', 'usage picked up an unrelated working folder');
    await click('[data-view="overview"]');
    await click('#agent-overview [data-go="agents"]');
    assert(node('all-workspaces').getAttribute('aria-pressed') === 'true', 'wrong global setup scope');
    assert(node('health-text').textContent.length, 'tray status missing');
    await click('[data-view="agents"]');
    await click('#one-project');
    assert(document.querySelector('#select-folder .folder-chip').title === project,
      'One project lost the selected folder');
    await click('[data-client=claude] button');
    assert(node('enable-dialog').open && !node('agent-test').hidden, 'configured project guide missing');
    await click('#enable-dialog .cancel');
    assert(!node('enable-dialog').open, 'cancel failed');
    assert(agentRow('claude')?.querySelector('.configured'), 'registration missing');
    await click('[data-view=overview]');
    assert(document.querySelector('#agent-summary [data-client=codex]').innerText.includes('user settings'),
      'agent summary missing');
    assert(node('onboarding').hidden, 'setup still offered for configured project');
    await click('#agent-overview [data-go="agents"]');
    assert(node('one-project').getAttribute('aria-pressed') === 'true' &&
      agentRow('claude')?.querySelector('.configured'), 'Manage lost the folder settings');
    await click('#all-workspaces');
    await click('[data-client=codex] button');
    await click('#agent-usage');
    assert(node('agent-filter').value === 'Codex',
      'workspace setup opened activity for a single folder');

    await click('[data-view="tray"]');
    assert(!node('tray').hidden, 'Settings page missing');
    checkTab();
    assert(node('tray-status').dataset.state === 'stopped' && !node('start').hidden, 'tray status missing');
    assert(node('tray-lifetime').textContent.length && node('tray-count').textContent === '0',
      'tray summary missing');
    assert(node('tray-agents').innerText.includes('No agents connected'), 'tray empty state missing');
    assert(node('tray').innerText.includes('keeps the shared server running') && node('probe').offsetWidth,
      'tray guidance missing');
    assert(node('manage-access').hidden && node('access-summary').innerText.includes('No folders'),
      'access list should be empty');
    await click('#probe');
    const checks = [...document.querySelectorAll('#probe-results [data-check]')].map((n) => n.dataset.check + '=' + n.dataset.state);
    assert(checks.join() === 'server=unavailable,shared=skipped,direct=passed', 'connection checks: ' + checks);
    assert(!node('probe-results').innerText.includes('Shared server read a sample file'), 'claimed an untested read');
    for (const [width, height] of [[800, 600], [1440, 900]]) {
      window.runtime.WindowSetSize(width, height);
      await new Promise((resolve) => setTimeout(resolve, 400));
      for (const mode of ['light', 'dark']) {
        await click('[data-theme="' + mode + '"]');
        noOverflow('tray page at ' + width + ' px in ' + mode);
        const stats = [...document.querySelectorAll('#tray-stats > div')].map(n => n.getBoundingClientRect());
        assert(stats.every(box => Math.abs(box.top - stats[0].top) < 1), 'tray stats misaligned');
      }
    }
    await click('[data-theme="system"]');
    await click('[data-panel="doctor"]');
    await click('#run');
    assert(node('output').textContent.includes('ok MCP stdio session') &&
      !node('output').textContent.includes('no registration') &&
      node('output').textContent.includes('skip shared server file access'), 'stdio check missing');
    window.runtime.EventsEmit('smoke-finished', 'PASS');
  } catch (error) {
    window.runtime.EventsEmit('smoke-finished', String(error));
  }
}
