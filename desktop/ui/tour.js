'use strict';

// Keep the tour read-only. Even a highlighted setup control requires a
// separate user action after the walkthrough has closed.
async function takeTour() {
  if (page !== 'agents') {
    singleProject = !supportsTray;
    await show('agents');
  }
  const needsFolder = singleProject && !root;
  const firstAction = document.querySelector('#agent-list .agent-row:not([hidden]) button');
  const steps = [
    {
      element: '[data-view="agents"]',
      popover: {
        title: 'Start with your coding agent',
        description: 'Open a local project in your agent. Cloud workspaces can’t reach TokenSaver on this computer. You can still use a cloud model.',
        side: 'right',
      },
    },
    {
      element: needsFolder || !supportsTray ? '#select-folder' : '#agents .period',
      popover: {
        title: needsFolder || !supportsTray ? 'Choose a project folder' : 'Choose what to share',
        description: needsFolder || !supportsTray
          ? 'Pick the folder the agent can read. Check the path before enabling access, especially if it contains private files.'
          : 'Choose One project for a single folder. Choose All workspaces to follow your agent’s current folder through the shared server.',
      },
    },
    {
      element: firstAction || '#agent-help',
      popover: {
        title: 'Review the setup',
        description: 'Choose Set up… to review and save settings. Save profile… creates a file to import. If a settings entry already exists, choose How to use.',
      },
    },
    {
      element: '[data-view="activity"]',
      popover: {
        title: 'Check a real tool call',
        description: 'Reopen your agent and ask it to use TokenSaver to read a file in your project. Open Activity here to see the call when recording is on.',
        side: 'right',
      },
    },
  ];
  const tour = window.driver.js.driver({
    steps,
    animate: false,
    disableActiveInteraction: true,
    showProgress: true,
    progressText: '{{current}} of {{total}}',
    nextBtnText: 'Next',
    prevBtnText: 'Back',
    doneBtnText: 'Finish',
    popoverClass: 'ts-tour',
    stagePadding: 4,
    stageRadius: 8,
    overlayOpacity: 0.55,
  });
  tour.drive();
}
click('tour', takeTour);
click('intro-tour', takeTour);
