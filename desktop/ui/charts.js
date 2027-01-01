'use strict';

const metrics = [
  ['estimated_tokens_saved', 'Est. tokens saved'],
  ['calls', 'Tool calls'],
  ['cache_hits', 'Cache hits'],
  ['errors', 'Errors'],
];
let metric = 'estimated_tokens_saved';
let activityChart;
function disposeChart() {
  activityChart?.destroy();
  activityChart = null;
}

// Group long histories before estimating tokens. Rounding each day separately
// would make a multi-day point disagree with the same period in the CLI.
function chartBuckets(series) {
  const width = Math.max(1, Math.ceil(series.length / 56));
  const result = [];
  for (let i = 0; i < series.length; i += width) {
    const chunk = series.slice(i, i + width);
    const bin = { start: chunk[0].label, end: chunk[chunk.length - 1].label };
    for (const key of ['calls', 'cache_hits', 'errors', 'compared_calls', 'original_bytes', 'returned_bytes'])
      bin[key] = chunk.reduce((n, d) => n + d[key], 0);
    const delta = bin.original_bytes - bin.returned_bytes;
    bin.estimated_tokens_saved =
      bin.calls && !bin.compared_calls ? null : Math.sign(delta) * Math.round(Math.abs(delta) / 4);
    result.push(bin);
  }
  return result;
}

function chartDate(iso, full) {
  return new Date(iso + 'T00:00:00Z').toLocaleDateString(undefined, {
    timeZone: 'UTC',
    day: 'numeric',
    month: 'short',
    year: full ? 'numeric' : undefined,
  });
}

function chartDetails(card, point) {
  card.replaceChildren();
  const {
    start,
    end,
    estimated_tokens_saved: saved,
    original_bytes: original,
    returned_bytes: returned,
    compared_calls: compared,
  } = point;
  add(
    card,
    'strong',
    start === end ? chartDate(start, true) : chartDate(start, true) + ' – ' + chartDate(end, true),
  );
  for (const [key, label] of metrics) {
    const row = add(card, 'div');
    row.className = 'tip-row';
    if (key === metric) row.classList.add('selected');
    const extra = key === 'estimated_tokens_saved' && saved < 0;
    add(row, 'span', extra ? 'Est. extra tokens' : label);
    add(row, 'b', point[key] == null ? '—' : number(Math.abs(point[key])));
  }
  const foot = add(card, 'div');
  foot.className = 'tip-foot';
  if (!compared) {
    add(foot, 'span', point.calls ? 'No comparable output' : 'No calls recorded');
    return;
  }
  const ratio = original ? (original - returned) / original : 0;
  const reduction = Math.abs(ratio).toLocaleString(undefined, { style: 'percent', maximumFractionDigits: 1 });
  add(
    foot,
    'span',
    returned === original
      ? 'Same output size'
      : original
        ? reduction + (ratio < 0 ? ' more output' : ' less output')
        : 'Output size',
  );
  add(foot, 'b', number(compared) + '/' + number(point.calls) + ' compared');
  // The bar measures savings. Growth has no bounded percentage scale.
  if (original && returned <= original) {
    const track = add(foot, 'div');
    track.className = 'tip-track';
    add(track, 'div').style.width = 100 * ratio + '%';
  }
  add(foot, 'small', number(original) + ' → ' + number(returned) + ' bytes');
}

function drawTrend(container, points, selected) {
  disposeChart();
  const [key, label] = selected;
  const canvas = container.querySelector('canvas');
  const card = container.nextElementSibling;
  const style = getComputedStyle(container);
  const color = (token) => style.getPropertyValue(token).trim();
  const ink = color('--signal');
  const font = { family: 'Space, sans-serif', size: 11, weight: 500 };
  const values = points.map((p) => p[key]);
  let index = -1;
  card.hidden = true;
  canvas.setAttribute(
    'aria-label',
    label + '. Use left and right arrows to inspect dates. Escape closes the details.',
  );
  const chart = new Chart(canvas, {
    type: 'line',
    data: {
      labels: points.map((p) => chartDate(p.start, points.length === 1)),
      datasets: [
        {
          data: values,
          borderColor: ink,
          borderWidth: 2.3,
          cubicInterpolationMode: 'monotone',
          fill: 'origin',
          pointRadius: points.map((_, i) =>
            points.length <= 10 || (values[i - 1] == null && values[i + 1] == null) ? 3 : 0,
          ),
          pointBackgroundColor: ink,
          pointBorderColor: color('--paper'),
          pointBorderWidth: 1.5,
          backgroundColor: ({ chart }) => {
            const area = chart.chartArea;
            if (!area) return 'transparent';
            const fill = chart.ctx.createLinearGradient(0, area.top, 0, area.bottom);
            fill.addColorStop(0, ink + '38');
            fill.addColorStop(1, ink + '03');
            return fill;
          },
        },
      ],
    },
    options: {
      animation: false,
      maintainAspectRatio: false,
      events: [],
      layout: { padding: { top: 9, right: 8 } },
      plugins: { tooltip: { enabled: false }, legend: { display: false } },
      scales: {
        x: {
          offset: points.length === 1,
          grid: { display: false },
          border: { display: false },
          ticks: { font, color: color('--muted'), maxTicksLimit: 7, maxRotation: 0, padding: 8 },
        },
        y: {
          beginAtZero: true,
          grace: '6%',
          border: { display: false, dash: [3, 4] },
          grid: { color: color('--line'), drawTicks: false },
          ticks: {
            font,
            color: color('--muted'),
            precision: 0,
            maxTicksLimit: 5,
            padding: 10,
            callback: (v) => v.toLocaleString(undefined, { notation: 'compact', maximumFractionDigits: 1 }),
          },
        },
      },
    },
    plugins: [
      {
        id: 'dateGuide',
        afterDatasetsDraw({ ctx, scales, chartArea: area }) {
          if (index < 0) return;
          const x = scales.x.getPixelForValue(index);
          ctx.save();
          ctx.strokeStyle = ink;
          ctx.globalAlpha = 0.65;
          ctx.setLineDash([4, 4]);
          ctx.beginPath();
          ctx.moveTo(x, area.top);
          ctx.lineTo(x, area.bottom);
          ctx.stroke();
          if (values[index] != null) {
            ctx.setLineDash([]);
            ctx.globalAlpha = 1;
            ctx.lineWidth = 2;
            ctx.fillStyle = color('--paper');
            ctx.beginPath();
            ctx.arc(x, scales.y.getPixelForValue(values[index]), 5, 0, 2 * Math.PI);
            ctx.fill();
            ctx.stroke();
          }
          ctx.restore();
        },
      },
    ],
  });
  activityChart = chart;

  function select(next) {
    if (index === next) return;
    index = next;
    chart.draw();
    card.hidden = index < 0;
    if (card.hidden) return;
    chartDetails(card, points[index]);
    const x = chart.scales.x.getPixelForValue(index);
    const width = card.offsetWidth;
    const left = x + width + 16 <= container.clientWidth ? x + 16 : x - width - 16;
    card.style.left = Math.max(0, Math.min(left, container.clientWidth - width)) + 'px';
  }
  canvas.onpointermove = canvas.onpointerdown = (e) => {
    const x = e.clientX - canvas.getBoundingClientRect().left;
    select(Math.max(0, Math.min(points.length - 1, chart.scales.x.getValueForPixel(x))));
  };
  canvas.onpointerleave = canvas.onblur = () => select(-1);
  canvas.onfocus = () => {
    if (index < 0) select(points.length - 1);
  };
  canvas.onkeydown = (e) => {
    if (e.key === 'Escape') return select(-1);
    const offset = { ArrowLeft: -1, ArrowRight: 1, Home: -points.length, End: points.length }[e.key];
    if (typeof offset !== 'number') return;
    e.preventDefault();
    select(Math.max(0, Math.min(points.length - 1, index + offset)));
  };
}

function renderMetrics(data) {
  disposeChart();
  const area = $('metrics'),
    t = data.totals;
  area.replaceChildren();
  area.hidden = !t.calls;
  if (!t.calls) return;
  const points = chartBuckets(data.series);
  if (!t.compared_calls && metric === metrics[0][0]) metric = 'calls';
  const grid = add(area, 'div');
  grid.className = 'numbers';
  grid.setAttribute('role', 'group');
  grid.setAttribute('aria-label', 'Choose a chart metric');
  const view = add(area, 'div');
  view.className = 'trend';
  const host = add(view, 'div');
  host.className = 'chart-host';
  const canvas = add(host, 'canvas');
  canvas.tabIndex = 0;
  canvas.setAttribute('role', 'img');
  const tip = add(view, 'div');
  tip.className = 'chart-card';
  tip.setAttribute('aria-live', 'polite');
  tip.hidden = true;
  for (const [key, label] of metrics) {
    const button = add(grid, 'button');
    button.dataset.metric = key;
    const savings = key === metrics[0][0];
    const available = !savings || t.compared_calls;
    add(button, 'span', savings && t[key] < 0 ? 'Est. extra tokens' : label);
    const value = Math.abs(t[key]);
    const total = add(button, 'strong', available ? (savings ? compactTokens(value) : number(value)) : '—');
    if (savings && available) total.setAttribute('aria-label', number(value));
    button.disabled = !available;
    button.onclick = () => {
      metric = key;
      refresh();
    };
  }
  function refresh() {
    for (const b of grid.children) b.setAttribute('aria-pressed', String(b.dataset.metric === metric));
    drawTrend(
      host,
      points,
      metrics.find(([key]) => key === metric),
    );
  }
  refresh();
  const note = t.compared_calls
    ? 'Net bytes saved ÷ 4 across ' +
      number(t.compared_calls) +
      ' comparable ' +
      (t.compared_calls === 1 ? 'call' : 'calls') +
      '. Includes measured tools and proxy edits in this view. Billing may differ.'
    : 'No comparable data recorded in this period.';
  add(
    area,
    'p',
    (points.length < data.series.length
      ? 'Grouped by ' + Math.ceil(data.series.length / 56) + ' days. '
      : '') + note,
  ).className = 'caption';
  refreshTheme = refresh;
}

let refreshTheme;
new MutationObserver(() => {
  if (activityChart) refreshTheme();
}).observe(document.documentElement, { attributeFilter: ['data-mode'] });
