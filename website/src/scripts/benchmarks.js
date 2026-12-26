// MTE Official Website — Native Performance Benchmarks Renderer
// Renders website/assets/benchmarks.json (schemaVersion: 1) in MTE's native
// workbench style: clear testbed spec strip, open hairline KPIs, two-pane
// interactive memory monitor (sidebar selector + bar/spline chart with inline
// readout, zero floating tooltip clutter), and a 3-column open breakdown grid.

import { withBase } from '../utils/url.ts';

const COMMIT_BASE_URL = 'https://github.com/Open-Mte/Mte/commit/';
const SVG_NS = 'http://www.w3.org/2000/svg';

const COPY = {
  'zh-CN': {
    loading: '正在加载性能基准数据…',
    error: '未能加载 benchmarks.json，请通过 HTTP 服务访问页面。',

    // Testbed inline meta
    cores: (n) => `${n} 核`,
    runsMedian: (n) => `${n} 轮中位数`,
    jsonLink: '原始数据 ↗',

    // Headline KPIs
    kpiStartup: '冷启动首帧',
    kpiIdleMem: '空闲常驻内存',
    kpiLargeOpen: (sz) => `${sz} 日志打开`,
    kpiScroll: (sz) => `${sz} 平滑滚动`,
    binarySub: (sz) => `二进制 ${sz}`,
    cpuSub: (pct) => `空闲 CPU ${pct}`,
    linesSub: (n) => (n >= 10000 ? `${(n / 10000).toFixed(1).replace(/\.0$/, '')} 万行` : `${n.toLocaleString('zh-CN')} 行`),
    scrollSub: (ms) => `CPU ${ms}/帧`,

    // Two-pane Memory Monitor Window
    winTitle: '内存收敛监控',
    sidebarHead: '采样场景',
    sceneEmpty: '空窗口',
    sceneEmptySub: '冷启动后内存回收',
    sceneWorkspace: (name) => (name ? `项目工作区 (${name})` : '项目工作区'),
    sceneWorkspaceSub: '打开仓库与源码常驻',
    sceneLarge: (sz) => (sz ? `大日志文件 (${sz})` : '大日志文件'),
    sceneLargeSub: (lines) => (lines ? `${lines}日志常驻` : '大日志文件常驻'),
    atSec: (s) => `第 ${s}s`,
    peakLabel: (v) => `峰值 ${v}`,
    deltaDrop: (pct) => `回收 ${pct}%`,
    deltaSteady: (diff) => `波动 ${diff}`,
    axisNote: (start, end) => `${start}s – ${end}s 物理内存 (phys_footprint)`,

    // 3-column open hairline breakdown
    c1Title: '常驻内存与启动',
    c1Empty: '空窗口',
    c1Workspace: (name) => (name ? `工作区 · ${name}` : '项目工作区'),
    c1Meta: (ms, cpu) => `首帧 ${ms} · CPU ${cpu}`,

    c2Title: '大文件加载拆解',
    c2Summary: (medSz, medMs, lgSz, lgMs) => `${medSz} ${medMs} · ${lgSz} ${lgMs}`,
    c2StageRead: '读取',
    c2StageSha: 'SHA-256',
    c2StageUtf8: 'UTF-8',
    c2StageBuf: '缓冲',
    c2CoreTotal: (ms) => `核心加载 ${ms}`,

    c3Title: '大文件滚动帧率',
    c3Glide: '平滑滚动 Glide',
    c3Fling: '惯性快滑 Fling',
    c3GlideMeta: (p50, p99, cpu) => `P50 ${p50} · P99 ${p99} · ${cpu}/帧`,
    c3FlingMeta: (p99, cpu, peak) => `P99 ${p99} · ${cpu}/帧 · 峰值 ${peak}`,
  },

  en: {
    loading: 'Loading benchmark data…',
    error: 'Unable to load benchmarks.json. Please serve the site over HTTP.',

    cores: (n) => `${n}-core`,
    runsMedian: (n) => `Median of ${n} runs`,
    jsonLink: 'Raw JSON ↗',

    kpiStartup: 'Cold Startup',
    kpiIdleMem: 'Idle Memory',
    kpiLargeOpen: (sz) => `${sz} Log Open`,
    kpiScroll: (sz) => `${sz} Scroll`,
    binarySub: (sz) => `Binary ${sz}`,
    cpuSub: (pct) => `Idle CPU ${pct}`,
    linesSub: (n) => (n >= 1000000 ? `${(n / 1000000).toFixed(2)}M lines` : n >= 1000 ? `${(n / 1000).toFixed(1)}k lines` : `${n} lines`),
    scrollSub: (ms) => `${ms}/frame CPU`,

    winTitle: 'Memory Convergence Monitor',
    sidebarHead: 'Scenes',
    sceneEmpty: 'Empty Window',
    sceneEmptySub: 'Post-launch reclamation',
    sceneWorkspace: (name) => (name ? `Workspace (${name})` : 'Workspace'),
    sceneWorkspaceSub: 'Repository & source open',
    sceneLarge: (sz) => (sz ? `Large Log (${sz})` : 'Large Log'),
    sceneLargeSub: (lines) => (lines ? `${lines} log open` : 'Large log resident'),
    atSec: (s) => `t = ${s}s`,
    peakLabel: (v) => `Peak ${v}`,
    deltaDrop: (pct) => `−${pct}% reclaimed`,
    deltaSteady: (diff) => `Δ ${diff}`,
    axisNote: (start, end) => `${start}s – ${end}s resident memory (phys_footprint)`,

    c1Title: 'Startup & Workspace',
    c1Empty: 'Empty Window',
    c1Workspace: (name) => (name ? `Workspace · ${name}` : 'Workspace'),
    c1Meta: (ms, cpu) => `First frame ${ms} · CPU ${cpu}`,

    c2Title: 'Large-File Load Breakdown',
    c2Summary: (medSz, medMs, lgSz, lgMs) => `${medSz} ${medMs} · ${lgSz} ${lgMs}`,
    c2StageRead: 'Read',
    c2StageSha: 'SHA-256',
    c2StageUtf8: 'UTF-8',
    c2StageBuf: 'Buffer',
    c2CoreTotal: (ms) => `Core load ${ms}`,

    c3Title: 'Large-File Scroll Pacing',
    c3Glide: 'Steady Glide',
    c3Fling: 'Momentum Fling',
    c3GlideMeta: (p50, p99, cpu) => `P50 ${p50} · P99 ${p99} · ${cpu}/f`,
    c3FlingMeta: (p99, cpu, peak) => `P99 ${p99} · ${cpu}/f · Peak ${peak}`,
  },
};

function fmtBytes(bytes, digits = 1) {
  if (typeof bytes !== 'number' || !Number.isFinite(bytes)) return '—';
  const gib = 1024 ** 3;
  const mib = 1024 ** 2;
  if (bytes >= gib) {
    const v = bytes / gib;
    return `${Math.abs(v - Math.round(v)) < 0.05 ? Math.round(v) : v.toFixed(digits)} GiB`;
  }
  if (bytes >= mib) {
    const v = bytes / mib;
    const isNearInt = v >= 10 && Math.abs(v - Math.round(v)) < 0.06;
    return `${isNearInt ? Math.round(v) : v.toFixed(digits)} MiB`;
  }
  return `${(bytes / 1024).toFixed(1)} KiB`;
}

function fmtSizeShort(bytes) {
  if (typeof bytes !== 'number' || !Number.isFinite(bytes)) return '';
  const mib = bytes / (1024 ** 2);
  if (mib >= 1024) return `${(mib / 1024).toFixed(1)} GiB`;
  if (mib >= 10) return `${Math.round(mib)} MiB`;
  return `${mib.toFixed(1)} MiB`;
}

function fmtMs(ms, compact = false) {
  if (typeof ms !== 'number' || !Number.isFinite(ms)) return '—';
  if (ms >= 1000) return `${(ms / 1000).toFixed(2)} s`;
  if (compact && ms >= 100) return `${Math.round(ms)} ms`;
  if (ms >= 10) return `${ms.toFixed(1)} ms`;
  return `${ms.toFixed(2)} ms`;
}

function fmtPct(pct) {
  if (typeof pct !== 'number' || !Number.isFinite(pct)) return '—';
  return pct < 10 ? `${pct.toFixed(2)}%` : `${pct.toFixed(1)}%`;
}

function fmtFps(fps) {
  if (typeof fps !== 'number' || !Number.isFinite(fps)) return '—';
  return fps === 0 ? '0' : fps.toFixed(1);
}

function fmtDate(iso) {
  if (!iso || typeof iso !== 'string') return '';
  const m = iso.match(/^(\d{4}-\d{2}-\d{2})/);
  return m ? m[1] : iso;
}

function fmtDisplay(display, refreshHz) {
  const parts = [];
  if (display) {
    const m = display.match(/(\d+\s*x\s*\d+)/i);
    parts.push(m ? m[1].replace(/\s*x\s*/i, '×') : display.split('(')[0].trim());
  }
  if (refreshHz) parts.push(`${Math.round(refreshHz)} Hz`);
  return parts.join(' · ');
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = String(text);
  return node;
}

function svgEl(tag, attrs = {}) {
  const node = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    node.setAttribute(k, String(v));
  }
  return node;
}

// Smooth monotone cubic spline that never overshoots flat series
function buildMonotonePath(pts) {
  const n = pts.length;
  if (n === 0) return '';
  if (n === 1) return `M${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`;
  if (n === 2) {
    return `M${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)} L${pts[1].x.toFixed(1)} ${pts[1].y.toFixed(1)}`;
  }

  const dx = new Array(n - 1);
  const dy = new Array(n - 1);
  const slope = new Array(n - 1);
  for (let i = 0; i < n - 1; i++) {
    dx[i] = pts[i + 1].x - pts[i].x;
    dy[i] = pts[i + 1].y - pts[i].y;
    slope[i] = dx[i] !== 0 ? dy[i] / dx[i] : 0;
  }

  const m = new Array(n);
  m[0] = slope[0];
  m[n - 1] = slope[n - 2];
  for (let i = 1; i < n - 1; i++) {
    if (slope[i - 1] * slope[i] <= 0) {
      m[i] = 0;
    } else {
      const w1 = dx[i - 1] + 2 * dx[i];
      const w2 = 2 * dx[i - 1] + dx[i];
      m[i] = (w1 + w2) / (w1 / slope[i - 1] + w2 / slope[i]);
    }
  }

  let d = `M${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`;
  for (let i = 0; i < n - 1; i++) {
    const h = dx[i] / 3;
    const c1x = pts[i].x + h;
    const c1y = pts[i].y + m[i] * h;
    const c2x = pts[i + 1].x - h;
    const c2y = pts[i + 1].y - m[i + 1] * h;
    d += ` C${c1x.toFixed(1)} ${c1y.toFixed(1)}, ${c2x.toFixed(1)} ${c2y.toFixed(1)}, ${pts[i + 1].x.toFixed(1)} ${pts[i + 1].y.toFixed(1)}`;
  }
  return d;
}

function renderDeviceMeta(metaEl, data, copy) {
  if (!metaEl) return;
  if (!data) {
    metaEl.textContent = '';
    return;
  }
  const m = data.machine || {};
  const v = data.versions || {};
  const cfg = data.config || {};

  const parts = [
    m.cpu ? `${m.cpu}${m.cpus ? ` (${copy.cores(m.cpus)})` : ''}` : null,
    m.memory ? fmtBytes(m.memory, 0) : null,
    m.os || null,
    m.display || m.refreshHz ? fmtDisplay(m.display, m.refreshHz).replace(' · ', ' ') : null,
    v.mte ? `MTE ${v.mte}` : null,
    v.go ? `Go ${v.go}` : null,
    v.mygo ? `MyGo ${v.mygo}` : null,
    cfg.runs ? copy.runsMedian(cfg.runs) : null,
    data.date ? fmtDate(data.date) : null,
  ].filter(Boolean);

  metaEl.replaceChildren();
  const appendSep = () => metaEl.appendChild(el('span', 'bench-meta-sep', '·'));

  parts.forEach((text, idx) => {
    if (idx > 0) appendSep();
    metaEl.appendChild(el('span', 'bench-meta-seg', text));
  });

  if (data.commit) {
    if (parts.length) appendSep();
    const sha = el('a', 'bench-meta-link', data.commit.slice(0, 7));
    sha.href = `${COMMIT_BASE_URL}${data.commit}`;
    sha.target = '_blank';
    sha.rel = 'noopener';
    metaEl.appendChild(sha);
  }

  if (parts.length || data.commit) appendSep();
  const jLink = el('a', 'bench-meta-link', copy.jsonLink);
  jLink.href = withBase('assets/benchmarks.json');
  jLink.target = '_blank';
  jLink.rel = 'noopener';
  metaEl.appendChild(jLink);
}

function renderKpiStrip(data, copy) {
  const st = data.scenes?.startup;
  const lg = data.scenes?.largeFileOpen;
  const sc = data.scenes?.largeFileScroll;

  const items = [];
  if (st) {
    items.push({
      label: copy.kpiStartup,
      value: fmtMs(st.firstFrameMs?.median, true),
      sub: data.app?.binarySize ? copy.binarySub(fmtBytes(data.app.binarySize)) : '',
      accent: true,
    });
    items.push({
      label: copy.kpiIdleMem,
      value: fmtBytes(st.idleMemory?.median),
      sub: copy.cpuSub(fmtPct(st.idleCpuPercent?.median)),
    });
  }
  if (lg) {
    items.push({
      label: copy.kpiLargeOpen(fmtSizeShort(lg.fileBytes)),
      value: fmtMs(lg.coldToVisibleMs?.median, true),
      sub: copy.linesSub(lg.lines || 0),
    });
  }
  if (sc?.glide) {
    items.push({
      label: copy.kpiScroll(fmtSizeShort(sc.fileBytes)),
      value: `${fmtFps(sc.glide.fps?.median)} FPS`,
      sub: copy.scrollSub(fmtMs(sc.glide.cpuMsPerFrame?.median)),
    });
  }

  if (!items.length) return null;

  const strip = el('div', 'bench-kpis');
  items.forEach((it) => {
    const cell = el('div', `bench-kpi${it.accent ? ' is-accent' : ''}`);
    cell.append(
      el('span', 'bench-kpi-label', it.label),
      el('strong', 'bench-kpi-val', it.value),
      el('span', 'bench-kpi-sub', it.sub)
    );
    strip.appendChild(cell);
  });
  return strip;
}

function describeDelta(points, copy) {
  if (!points || points.length < 2) return '';
  const first = points[0].footprint || 0;
  const last = points[points.length - 1].footprint || 0;
  if (first > 0 && last < first * 0.85) {
    const dropPct = Math.round(((first - last) / first) * 100);
    return copy.deltaDrop(dropPct);
  }
  const diffMiB = Math.abs(last - first) / (1024 ** 2);
  const sign = last >= first ? '+' : '−';
  return copy.deltaSteady(`${diffMiB < 0.15 ? '±0.1' : `${sign}${diffMiB.toFixed(1)}`} MiB`);
}

function renderTimelineWindow(data, copy, uiState, onMutate) {
  const tl = data.memoryTimeline;
  if (!tl) return null;

  const largeSz = fmtSizeShort(data.scenes?.largeFileOpen?.fileBytes || data.config?.largeFileBytes);
  const wsName = data.scenes?.workspace?.workspaceName || data.config?.workspaceName || '';

  const scenes = [
    {
      key: 'empty',
      label: copy.sceneEmpty,
      sub: copy.sceneEmptySub,
      color: 'var(--c-green)',
      glow: 'var(--c-teal)',
      points: Array.isArray(tl.empty) ? tl.empty : [],
    },
    {
      key: 'workspace',
      label: copy.sceneWorkspace(wsName),
      sub: copy.sceneWorkspaceSub,
      color: 'var(--accent)',
      glow: 'var(--accent-2)',
      points: Array.isArray(tl.workspace) ? tl.workspace : [],
    },
    {
      key: 'largeFile',
      label: copy.sceneLarge(largeSz),
      sub: copy.sceneLargeSub(
        (data.scenes?.largeFileOpen?.lines || data.config?.largeFileLines)
          ? copy.linesSub(data.scenes?.largeFileOpen?.lines || data.config?.largeFileLines)
          : ''
      ),
      color: 'var(--c-violet)',
      glow: 'var(--c-violet)',
      points: Array.isArray(tl.largeFile) ? tl.largeFile : [],
    },
  ].filter((s) => s.points.length > 0);

  if (!scenes.length) return null;

  if (!scenes.some((s) => s.key === uiState.activeScene)) {
    uiState.activeScene = scenes[0].key;
  }

  const maxFinalMem = Math.max(
    1,
    ...scenes.map((s) => s.points[s.points.length - 1]?.footprint || 0)
  );

  // Native MTE Two-Pane Monitor Window (matches .mte-window + .feat-visual chrome)
  const win = el('div', 'bench-window feat-visual');

  // Header bar with macOS traffic lights
  const head = el('div', 'fv-head bench-win-head');
  const lights = el('div', 'mte-lights');
  lights.setAttribute('aria-hidden', 'true');
  lights.append(el('span', 'dot r'), el('span', 'dot y'), el('span', 'dot g'));
  const spacer = el('span', 'bench-win-spacer');
  spacer.setAttribute('aria-hidden', 'true');
  head.append(
    lights,
    el('span', 'bench-win-title', copy.winTitle),
    spacer
  );
  win.appendChild(head);

  // Two-pane body: Left scene sidebar + Right auto-scaled bar/spline monitor
  const body = el('div', 'bench-monitor-body');

  // Left sidebar
  const side = el('div', 'bench-monitor-side');
  side.appendChild(el('div', 'bench-side-title', copy.sidebarHead));
  const sceneButtons = new Map();

  scenes.forEach((s) => {
    const last = s.points[s.points.length - 1];
    const btn = el('button', 'bench-scene-btn');
    btn.type = 'button';
    btn.style.setProperty('--scene-color', s.color);
    btn.style.setProperty('--scene-glow', s.glow);

    const rowTop = el('div', 'bench-scene-top');
    const nameWrap = el('span', 'bench-scene-name');
    const dot = el('i', 'bench-dot');
    dot.style.background = s.color;
    nameWrap.append(dot, document.createTextNode(s.label));
    rowTop.append(
      nameWrap,
      el('strong', 'bench-scene-val', fmtBytes(last?.footprint))
    );

    const relTrack = el('div', 'bench-scene-track');
    const relFill = el('span', 'bench-scene-fill');
    relFill.style.width = `${Math.max(8, ((last?.footprint || 0) / maxFinalMem) * 100).toFixed(1)}%`;
    relTrack.appendChild(relFill);

    const rowBot = el('div', 'bench-scene-bot');
    rowBot.append(
      el('span', '', s.sub),
      el('em', '', describeDelta(s.points, copy))
    );

    btn.append(rowTop, relTrack, rowBot);
    btn.addEventListener('click', () => {
      if (uiState.activeScene === s.key) return;
      uiState.activeScene = s.key;
      uiState.hoverIdx = null;
      uiState.chartAnimated = true;
      draw({ animate: !window.matchMedia('(prefers-reduced-motion: reduce)').matches });
      onMutate?.();
    });
    side.appendChild(btn);
    sceneButtons.set(s.key, btn);
  });

  // Right chart pane
  const main = el('div', 'bench-monitor-main');
  const readoutBar = el('div', 'bench-readout-bar');
  const readoutVal = el('strong', 'bench-readout-val');
  readoutBar.appendChild(readoutVal);

  const svgWrap = el('div', 'bench-svg-wrap');
  const axisFoot = el('div', 'bench-axis-foot');
  main.append(readoutBar, svgWrap, axisFoot);

  body.append(side, main);
  win.appendChild(body);

  let traceRafId = 0;
  let waitRafId = 0;
  let visibleSince = 0;
  let io = null;
  let disposed = false;

  function cancelTrace() {
    if (traceRafId) {
      cancelAnimationFrame(traceRafId);
      traceRafId = 0;
    }
  }

  function stopRevealWatch() {
    if (io) {
      io.disconnect();
      io = null;
    }
    if (waitRafId) {
      cancelAnimationFrame(waitRafId);
      waitRafId = 0;
    }
    window.removeEventListener('scroll', checkWinVisible);
  }

  function draw({ animate = false, preReveal = false } = {}) {
    cancelTrace();
    const scene = scenes.find((s) => s.key === uiState.activeScene) || scenes[0];
    const pts = scene.points;
    const activeIdx =
      uiState.hoverIdx !== null && uiState.hoverIdx >= 0 && uiState.hoverIdx < pts.length
        ? uiState.hoverIdx
        : pts.length - 1;
    const activePt = pts[activeIdx];
    const maxPeakBytes = Math.max(...pts.map((p) => Math.max(p.peak || 0, p.footprint || 0)));

    main.style.setProperty('--scene-color', scene.color);
    main.style.setProperty('--scene-glow', scene.glow);

    sceneButtons.forEach((btn, key) => {
      btn.classList.toggle('is-active', key === scene.key);
      btn.setAttribute('aria-pressed', String(key === scene.key));
    });

    readoutVal.textContent = fmtBytes(preReveal || animate ? pts[0].footprint : activePt.footprint);
    axisFoot.textContent = copy.axisNote(pts[0].sec, pts[pts.length - 1].sec);

    // Chart geometry with generous left/right/top/bottom margins (zero clipping!)
    const W = 680;
    const H = 224;
    const padL = 56;
    const padR = 20;
    const padT = 22;
    const padB = 30;
    const plotW = W - padL - padR;
    const plotH = H - padT - padB;

    const maxMiB = Math.max(40, maxPeakBytes / (1024 ** 2));
    const rawStep = maxMiB / 3.4;
    const niceSteps = [20, 25, 40, 50, 80, 100, 150, 200, 250];
    const stepMiB = niceSteps.find((s) => s >= rawStep) || Math.ceil(rawStep / 50) * 50;
    const yCeilMiB = Math.ceil((maxMiB * 1.14) / stepMiB) * stepMiB;
    const yTicks = [];
    for (let v = 0; v <= yCeilMiB; v += stepMiB) yTicks.push(v);

    const xCenter = (i) => (pts.length <= 1 ? padL + plotW * 0.5 : padL + (i / (pts.length - 1)) * plotW);
    const yOf = (bytes) => {
      const mib = (bytes || 0) / (1024 ** 2);
      return padT + plotH - (mib / yCeilMiB) * plotH;
    };

    const svg = svgEl('svg', {
      class: 'bench-svg',
      viewBox: `0 0 ${W} ${H}`,
      role: 'img',
      'aria-label': `${copy.winTitle}: ${scene.label}`,
    });

    // Soft MTE brand gradient + ECG sweep clipPath
    const defs = svgEl('defs');
    const gradArea = svgEl('linearGradient', {
      id: 'bench-line-area',
      x1: '0',
      y1: '0',
      x2: '0',
      y2: '1',
    });
    const ar1 = svgEl('stop', { offset: '0%', 'stop-opacity': '0.22' });
    ar1.style.stopColor = scene.color;
    const ar2 = svgEl('stop', { offset: '100%', 'stop-opacity': '0' });
    ar2.style.stopColor = scene.color;
    gradArea.append(ar1, ar2);
    defs.appendChild(gradArea);

    const clipLeft = padL - 8;
    const fullClipW = W - clipLeft;
    const clipPath = svgEl('clipPath', { id: 'bench-trace-clip' });
    const clipRect = svgEl('rect', {
      x: clipLeft,
      y: 0,
      width: preReveal || animate ? 0 : fullClipW,
      height: H,
    });
    clipPath.appendChild(clipRect);
    defs.appendChild(clipPath);
    svg.appendChild(defs);

    // Subtle horizontal gridlines + Y-axis labels
    yTicks.forEach((mib) => {
      const y = padT + plotH - (mib / yCeilMiB) * plotH;
      svg.appendChild(
        svgEl('path', {
          d: `M${padL} ${y.toFixed(1)} H${W - padR}`,
          class: mib === 0 ? 'bench-axis-line' : 'bench-grid-line',
        })
      );
      const t = svgEl('text', {
        x: padL - 10,
        y: (y + 3.5).toFixed(1),
        'text-anchor': 'end',
        class: 'bench-axis-text',
      });
      t.textContent = mib === 0 ? '0' : `${mib}`;
      svg.appendChild(t);
    });

    // Subtle Y unit tag at top-left
    const unitTag = svgEl('text', {
      x: padL - 10,
      y: padT - 9,
      'text-anchor': 'end',
      class: 'bench-unit-text',
    });
    unitTag.textContent = 'MiB';
    svg.appendChild(unitTag);

    // Subtle dashed lifetime peak line when peak meaningfully exceeds settled footprint
    const settledBytes = pts[pts.length - 1].footprint || 0;
    if (maxPeakBytes > settledBytes * 1.06) {
      const py = yOf(maxPeakBytes);
      svg.appendChild(
        svgEl('path', {
          d: `M${padL} ${py.toFixed(1)} H${W - padR}`,
          class: 'bench-peak-line',
        })
      );
      const pTag = svgEl('text', {
        x: W - padR,
        y: (py - 6).toFixed(1),
        'text-anchor': 'end',
        class: 'bench-peak-text',
      });
      pTag.textContent = copy.peakLabel(fmtBytes(maxPeakBytes));
      svg.appendChild(pTag);
    }

    const coords = pts.map((p, idx) => ({
      sec: p.sec,
      val: p.footprint,
      x: xCenter(idx),
      y: yOf(p.footprint),
    }));

    const lineD = buildMonotonePath(coords);
    const areaD = `${lineD} L${coords[coords.length - 1].x.toFixed(1)} ${(padT + plotH).toFixed(1)} L${coords[0].x.toFixed(1)} ${(padT + plotH).toFixed(1)} Z`;

    // Clipped curve layer (reveals smoothly left-to-right during ECG trace)
    const traceLayer = svgEl('g', { 'clip-path': 'url(#bench-trace-clip)' });
    traceLayer.appendChild(svgEl('path', { d: areaD, fill: 'url(#bench-line-area)', class: 'bench-area' }));

    const showStaticActive = !preReveal && !animate;
    const actCoord = coords[activeIdx];
    if (showStaticActive && actCoord) {
      traceLayer.appendChild(
        svgEl('path', {
          d: `M${actCoord.x.toFixed(1)} ${actCoord.y.toFixed(1)} V${(padT + plotH).toFixed(1)}`,
          class: 'bench-guide-line',
        })
      );
    }

    const splineEl = svgEl('path', { d: lineD, class: 'bench-spline' });
    traceLayer.appendChild(splineEl);

    const dense = coords.length > 16;

    if (showStaticActive && actCoord) {
      traceLayer.appendChild(
        svgEl('circle', {
          cx: actCoord.x.toFixed(1),
          cy: actCoord.y.toFixed(1),
          r: 7.5,
          class: 'bench-pt-halo',
        })
      );
      traceLayer.appendChild(
        svgEl('circle', {
          cx: actCoord.x.toFixed(1),
          cy: actCoord.y.toFixed(1),
          r: 4.2,
          class: 'bench-pt-dot is-active',
        })
      );
    }
    svg.appendChild(traceLayer);

    // Sparse X-axis labels (e.g. 1s, 15s, 30s, 45s, 60s) & active value tag
    const firstSec = coords[0]?.sec ?? 0;
    const lastSec = coords[coords.length - 1]?.sec ?? 0;
    const tickStepSec = lastSec >= 50 ? 15 : lastSec >= 25 ? 10 : 5;
    const xLabelEls = coords.map((c, idx) => {
      const isAct = showStaticActive && idx === activeIdx;
      const showTick =
        coords.length <= 8 ||
        idx === 0 ||
        idx === coords.length - 1 ||
        (c.sec % tickStepSec === 0 && c.sec > firstSec + tickStepSec * 0.4 && c.sec < lastSec - tickStepSec * 0.4);
      let t = null;
      if (showTick) {
        t = svgEl('text', {
          x: c.x.toFixed(1),
          y: H - 8,
          'text-anchor': 'middle',
          class: `bench-axis-text${isAct ? ' is-active' : ''}`,
        });
        t.textContent = `${c.sec}s`;
        svg.appendChild(t);
      }

      if (isAct) {
        const anchor =
          idx === 0 || (dense && c.x < padL + 56)
            ? 'start'
            : idx === coords.length - 1 || (dense && c.x > W - padR - 56)
              ? 'end'
              : 'middle';
        const valLbl = svgEl('text', {
          x: c.x.toFixed(1),
          y: Math.max(padT + 10, c.y - 11).toFixed(1),
          'text-anchor': anchor,
          class: 'bench-bar-val',
        });
        valLbl.textContent = dense ? `${c.sec}s · ${fmtBytes(c.val)}` : fmtBytes(c.val);
        svg.appendChild(valLbl);
      }
      return t;
    });

    // ECG luminous tracer head (only mounted while tracing)
    let traceGuide = null;
    let traceGlow = null;
    let traceRing = null;
    let traceDot = null;
    if (animate && coords.length > 0) {
      const c0 = coords[0];
      traceGuide = svgEl('path', {
        d: `M${c0.x.toFixed(1)} ${c0.y.toFixed(1)} V${(padT + plotH).toFixed(1)}`,
        class: 'bench-guide-line',
      });
      traceGlow = svgEl('circle', { cx: c0.x.toFixed(1), cy: c0.y.toFixed(1), r: 12, class: 'bench-trace-glow' });
      traceRing = svgEl('circle', { cx: c0.x.toFixed(1), cy: c0.y.toFixed(1), r: 6.5, class: 'bench-trace-ring' });
      traceDot = svgEl('circle', { cx: c0.x.toFixed(1), cy: c0.y.toFixed(1), r: 3.8, class: 'bench-trace-dot' });
      svg.append(traceGuide, traceGlow, traceRing, traceDot);
    }

    // Interactive full-column hit zones aligned to each point
    const stepX = pts.length > 1 ? plotW / (pts.length - 1) : plotW;
    coords.forEach((c, idx) => {
      const left = idx === 0 ? padL - 10 : c.x - stepX * 0.5;
      const width = idx === 0 || idx === coords.length - 1 ? stepX * 0.5 + 10 : stepX;
      const hit = svgEl('rect', {
        x: left.toFixed(1),
        y: padT,
        width: Math.max(dense ? 4 : 12, width).toFixed(1),
        height: plotH + padB,
        fill: 'transparent',
        class: 'bench-hit-col',
      });
      const select = () => {
        if (uiState.hoverIdx === idx && !traceRafId) return;
        uiState.chartAnimated = true;
        uiState.hoverIdx = idx;
        stopRevealWatch();
        draw({ animate: false });
        onMutate?.();
      };
      hit.addEventListener('pointerenter', select);
      hit.addEventListener('click', select);
      svg.appendChild(hit);
    });

    svgWrap.replaceChildren(svg);

    if (animate && typeof splineEl.getTotalLength === 'function') {
      const totalLen = splineEl.getTotalLength();
      if (!(totalLen > 0)) {
        draw({ animate: false });
        return;
      }
      const duration = 960;
      const t0 = performance.now();
      let lastLitIdx = -1;

      function stepTrace(now) {
        if (disposed) return;
        const t = Math.min(1, (now - t0) / duration);
        const eased = 1 - Math.pow(1 - t, 2.35);
        const pt = splineEl.getPointAtLength(totalLen * eased);
        const cx = pt.x;
        const cy = pt.y;

        clipRect.setAttribute('width', Math.max(0, cx - clipLeft).toFixed(1));
        traceGuide.setAttribute('d', `M${cx.toFixed(1)} ${cy.toFixed(1)} V${(padT + plotH).toFixed(1)}`);
        traceGlow.setAttribute('cx', cx.toFixed(1));
        traceGlow.setAttribute('cy', cy.toFixed(1));
        traceRing.setAttribute('cx', cx.toFixed(1));
        traceRing.setAttribute('cy', cy.toFixed(1));
        traceDot.setAttribute('cx', cx.toFixed(1));
        traceDot.setAttribute('cy', cy.toFixed(1));

        const liveMiB = Math.max(0, ((padT + plotH - cy) / plotH) * yCeilMiB);
        readoutVal.textContent = fmtBytes(liveMiB * (1024 ** 2));

        // Highlight nearest X-axis timestamp as the tracer sweeps across
        const nearIdx = Math.max(
          0,
          Math.min(coords.length - 1, Math.round(((cx - padL) / Math.max(plotW, 1)) * (coords.length - 1)))
        );
        if (nearIdx !== lastLitIdx) {
          if (lastLitIdx >= 0 && xLabelEls[lastLitIdx]) xLabelEls[lastLitIdx].classList.remove('is-active');
          if (xLabelEls[nearIdx]) xLabelEls[nearIdx].classList.add('is-active');
          lastLitIdx = nearIdx;
        }

        onMutate?.();

        if (t < 1) {
          traceRafId = requestAnimationFrame(stepTrace);
        } else {
          traceRafId = 0;
          draw({ animate: false });
          onMutate?.();
        }
      }

      traceRafId = requestAnimationFrame(stepTrace);
    }
  }

  function isWinInViewport() {
    const r = win.getBoundingClientRect();
    const vh = window.innerHeight || 900;
    return r.height > 0 && r.top < vh * 0.85 && r.bottom > 60;
  }

  function isWinVisuallyReady() {
    const op = parseFloat(getComputedStyle(win).opacity);
    if (Number.isFinite(op) && op < 0.45) return false;
    if (
      document.documentElement.classList.contains('has-particle-scroll') &&
      document.documentElement.classList.contains('ps-scrolling')
    ) {
      return false;
    }
    return true;
  }

  function triggerInitialTrace() {
    if (disposed || uiState.chartAnimated) return;
    uiState.chartAnimated = true;
    stopRevealWatch();
    draw({ animate: true });
    onMutate?.();
  }

  function pollWinReady(now) {
    waitRafId = 0;
    if (disposed || uiState.chartAnimated) return;
    if (!isWinInViewport()) {
      visibleSince = 0;
      return;
    }
    if (!visibleSince) visibleSince = now;
    if (isWinVisuallyReady() || now - visibleSince > 1400) {
      triggerInitialTrace();
      return;
    }
    waitRafId = requestAnimationFrame(pollWinReady);
  }

  function checkWinVisible() {
    if (disposed || uiState.chartAnimated) return;
    if (!isWinInViewport()) {
      visibleSince = 0;
      return;
    }
    if (isWinVisuallyReady()) {
      triggerInitialTrace();
    } else if (!waitRafId) {
      waitRafId = requestAnimationFrame(pollWinReady);
    }
  }

  svgWrap.addEventListener('pointerleave', () => {
    if (uiState.hoverIdx === null) return;
    uiState.hoverIdx = null;
    draw({ animate: false });
    onMutate?.();
  });

  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  if (reducedMotion || uiState.chartAnimated) {
    uiState.chartAnimated = true;
    draw({ animate: false });
  } else {
    draw({ preReveal: true });
  }

  win._benchStartWatch = () => {
    if (reducedMotion || uiState.chartAnimated || disposed) return;
    if ('IntersectionObserver' in window) {
      io = new IntersectionObserver(
        (obsEntries) => {
          if (obsEntries.some((en) => en.isIntersecting)) checkWinVisible();
        },
        { threshold: 0.2 }
      );
      io.observe(win);
    }
    window.addEventListener('scroll', checkWinVisible, { passive: true });
    requestAnimationFrame(checkWinVisible);
  };

  win._benchDestroy = () => {
    disposed = true;
    cancelTrace();
    stopRevealWatch();
  };

  return win;
}

function renderBreakdownGrid(data, copy) {
  const st = data.scenes?.startup;
  const ws = data.scenes?.workspace;
  const med = data.scenes?.mediumFileOpen;
  const lg = data.scenes?.largeFileOpen;
  const sc = data.scenes?.largeFileScroll;

  const grid = el('div', 'bench-spec-grid');

  // Column 1: Startup & Workspace footprint bars
  if (st || ws) {
    const col = el('div', 'bench-spec-item');
    col.appendChild(el('h4', '', copy.c1Title));
    const maxMem = Math.max(st?.idleMemory?.median || 0, ws?.idleMemory?.median || 0, 1);

    const rows = [
      st
        ? {
            name: copy.c1Empty,
            val: fmtBytes(st.idleMemory?.median),
            meta: copy.c1Meta(fmtMs(st.firstFrameMs?.median, true), fmtPct(st.idleCpuPercent?.median)),
            pct: ((st.idleMemory?.median || 0) / maxMem) * 100,
            color: 'var(--c-green)',
          }
        : null,
      ws
        ? {
            name: copy.c1Workspace(ws.workspaceName || data.config?.workspaceName),
            val: fmtBytes(ws.idleMemory?.median),
            meta: copy.c1Meta(fmtMs(ws.firstFrameMs?.median, true), fmtPct(ws.idleCpuPercent?.median)),
            pct: ((ws.idleMemory?.median || 0) / maxMem) * 100,
            color: 'var(--accent)',
          }
        : null,
    ].filter(Boolean);

    const list = el('div', 'bench-mini-list');
    rows.forEach((r) => {
      const row = el('div', 'bench-mini-row');
      const top = el('div', 'bench-mini-top');
      top.append(el('span', '', r.name), el('strong', '', r.val));
      const track = el('div', 'bench-bar-track');
      const fill = el('div', 'bench-bar-fill');
      fill.style.width = `${Math.max(6, Math.min(100, r.pct)).toFixed(1)}%`;
      fill.style.background = r.color;
      track.appendChild(fill);
      row.append(top, track, el('div', 'bench-mini-meta', r.meta));
      list.appendChild(row);
    });
    col.appendChild(list);
    grid.appendChild(col);
  }

  // Column 2: Large-file open & 4-stage core breakdown
  if (lg || med) {
    const col = el('div', 'bench-spec-item');
    col.appendChild(el('h4', '', copy.c2Title));

    const summaryText =
      med && lg
        ? copy.c2Summary(
            fmtSizeShort(med.fileBytes),
            fmtMs(med.coldToVisibleMs?.median, true),
            fmtSizeShort(lg.fileBytes),
            fmtMs(lg.coldToVisibleMs?.median, true)
          )
        : lg
          ? `${fmtSizeShort(lg.fileBytes)} · ${fmtMs(lg.coldToVisibleMs?.median, true)}`
          : `${fmtSizeShort(med.fileBytes)} · ${fmtMs(med.coldToVisibleMs?.median, true)}`;
    col.appendChild(el('div', 'bench-spec-sub', summaryText));

    const bd = lg?.coreBreakdownMs;
    if (bd && bd.total > 0) {
      const stages = [
        { label: copy.c2StageRead, ms: bd.readFile, color: 'var(--c-teal)' },
        { label: copy.c2StageSha, ms: bd.sha256, color: 'var(--accent)' },
        { label: copy.c2StageUtf8, ms: bd.utf8Decode, color: 'var(--c-amber)' },
        { label: copy.c2StageBuf, ms: bd.newBuffer, color: 'var(--c-violet)' },
      ].filter((s) => typeof s.ms === 'number' && s.ms >= 0);

      const stack = el('div', 'bench-stack-bar');
      const legend = el('div', 'bench-stack-list');
      stages.forEach((s) => {
        const pct = (s.ms / bd.total) * 100;
        const seg = el('span', 'bench-stack-seg');
        seg.style.width = `${pct.toFixed(2)}%`;
        seg.style.background = s.color;
        stack.appendChild(seg);

        const li = el('span', 'bench-stack-chip');
        const dot = el('i', 'bench-dot');
        dot.style.background = s.color;
        li.append(dot, el('span', '', s.label), el('strong', '', fmtMs(s.ms)));
        legend.appendChild(li);
      });
      col.append(stack, legend, el('div', 'bench-mini-meta', copy.c2CoreTotal(fmtMs(bd.total))));
    }
    grid.appendChild(col);
  }

  // Column 3: Large-file scroll pacing (Glide & Fling)
  if (sc) {
    const refreshHz = data.machine?.refreshHz || 60;
    const col = el('div', 'bench-spec-item');
    col.appendChild(el('h4', '', copy.c3Title));

    const list = el('div', 'bench-mini-list');
    const modes = [
      sc.glide
        ? {
            name: copy.c3Glide,
            val: `${fmtFps(sc.glide.fps?.median)} FPS`,
            pct: ((sc.glide.fps?.median || 0) / refreshHz) * 100,
            meta: copy.c3GlideMeta(
              fmtMs(sc.glide.p50Ms?.median),
              fmtMs(sc.glide.p99Ms?.median),
              fmtMs(sc.glide.cpuMsPerFrame?.median)
            ),
          }
        : null,
      sc.fling
        ? {
            name: copy.c3Fling,
            val: `${fmtFps(sc.fling.fps?.median)} FPS`,
            pct: ((sc.fling.fps?.median || 0) / refreshHz) * 100,
            meta: copy.c3FlingMeta(
              fmtMs(sc.fling.p99Ms?.median),
              fmtMs(sc.fling.cpuMsPerFrame?.median),
              fmtBytes(sc.fling.peakMemory?.median)
            ),
          }
        : null,
    ].filter(Boolean);

    modes.forEach((m) => {
      const row = el('div', 'bench-mini-row');
      const top = el('div', 'bench-mini-top');
      top.append(el('span', '', m.name), el('strong', '', m.val));
      const track = el('div', 'bench-bar-track');
      const fill = el('div', 'bench-bar-fill is-green');
      fill.style.width = `${Math.max(4, Math.min(100, m.pct)).toFixed(1)}%`;
      track.appendChild(fill);
      row.append(top, track, el('div', 'bench-mini-meta', m.meta));
      list.appendChild(row);
    });
    col.appendChild(list);
    grid.appendChild(col);
  }

  return grid.children.length ? grid : null;
}

function parseNumericMetric(text) {
  const m = String(text || '').trim().match(/^(\d+(?:\.\d+)?)(.*)$/);
  if (!m) return null;
  const dot = m[1].indexOf('.');
  return {
    target: parseFloat(m[1]),
    decimals: dot >= 0 ? m[1].length - dot - 1 : 0,
    suffix: m[2] || '',
    finalText: text,
  };
}

function setupKpiRollAnimation(strip, uiState, onMutate) {
  if (!strip || uiState.kpisAnimated) return () => {};
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    uiState.kpisAnimated = true;
    return () => {};
  }

  const entries = Array.from(strip.querySelectorAll('.bench-kpi-val'))
    .map((node, index) => {
      const parsed = parseNumericMetric(node.textContent);
      if (!parsed) return null;
      return { node, index, ...parsed };
    })
    .filter(Boolean);

  if (!entries.length) return () => {};

  // Show zeroed baseline until scrolled into view to avoid flash before rolling up
  entries.forEach((e) => {
    e.node.textContent = `${(0).toFixed(e.decimals)}${e.suffix}`;
  });

  let rafId = 0;
  let waitRafId = 0;
  let visibleSince = 0;
  let started = false;
  let disposed = false;
  let io = null;

  function stopWatchers() {
    if (io) {
      io.disconnect();
      io = null;
    }
    if (waitRafId) {
      cancelAnimationFrame(waitRafId);
      waitRafId = 0;
    }
    window.removeEventListener('scroll', checkVisible);
  }

  function startRoll() {
    if (started || disposed) return;
    started = true;
    uiState.kpisAnimated = true;
    stopWatchers();

    const duration = 950;
    const stagger = 85;
    const t0 = performance.now();

    function step(now) {
      if (disposed) return;
      let allDone = true;
      for (const e of entries) {
        const elapsed = now - t0 - e.index * stagger;
        if (elapsed <= 0) {
          allDone = false;
          continue;
        }
        const t = Math.min(1, elapsed / duration);
        if (t < 1) allDone = false;
        const eased = 1 - Math.pow(1 - t, 3.4);
        const cur = e.target * eased;
        e.node.textContent = t >= 1 ? e.finalText : `${cur.toFixed(e.decimals)}${e.suffix}`;
      }
      onMutate?.();
      if (!allDone) {
        rafId = requestAnimationFrame(step);
      } else {
        rafId = 0;
      }
    }

    rafId = requestAnimationFrame(step);
  }

  function isInViewport() {
    const r = strip.getBoundingClientRect();
    const vh = window.innerHeight || 900;
    return r.height > 0 && r.top < vh * 0.88 && r.bottom > 40;
  }

  function isVisuallyReady() {
    const op = parseFloat(getComputedStyle(strip).opacity);
    if (Number.isFinite(op) && op < 0.45) return false;
    if (
      document.documentElement.classList.contains('has-particle-scroll') &&
      document.documentElement.classList.contains('ps-scrolling')
    ) {
      return false;
    }
    return true;
  }

  function pollUntilReady(now) {
    waitRafId = 0;
    if (started || disposed) return;
    if (!isInViewport()) {
      visibleSince = 0;
      return;
    }
    if (!visibleSince) visibleSince = now;
    if (isVisuallyReady() || now - visibleSince > 1400) {
      startRoll();
      return;
    }
    waitRafId = requestAnimationFrame(pollUntilReady);
  }

  function checkVisible() {
    if (started || disposed) return;
    if (!isInViewport()) {
      visibleSince = 0;
      return;
    }
    if (isVisuallyReady()) {
      startRoll();
    } else if (!waitRafId) {
      waitRafId = requestAnimationFrame(pollUntilReady);
    }
  }

  if ('IntersectionObserver' in window) {
    io = new IntersectionObserver(
      (obsEntries) => {
        if (obsEntries.some((en) => en.isIntersecting)) {
          checkVisible();
        }
      },
      { threshold: 0.2 }
    );
    io.observe(strip);
  }
  window.addEventListener('scroll', checkVisible, { passive: true });
  requestAnimationFrame(checkVisible);

  return () => {
    disposed = true;
    stopWatchers();
    if (rafId) cancelAnimationFrame(rafId);
  };
}

export function initBenchmarks({ getLang, onRendered, onMutate } = {}) {
  const root = document.getElementById('benchmarks-root');
  const metaEl = document.getElementById('benchmarks-meta');
  if (!root) {
    return { setLang() {}, reload() {} };
  }

  let data = null;
  let loadFailed = false;
  let cleanupKpiAnim = () => {};
  let cleanupChartAnim = () => {};
  const uiState = {
    activeScene: 'empty',
    hoverIdx: null,
    kpisAnimated: false,
    chartAnimated: false,
  };

  function currentCopy() {
    const lang = getLang ? getLang() : 'zh-CN';
    return COPY[lang] || COPY['zh-CN'];
  }

  function render() {
    cleanupKpiAnim();
    cleanupKpiAnim = () => {};
    cleanupChartAnim();
    cleanupChartAnim = () => {};

    const copy = currentCopy();

    if (!data) {
      if (metaEl) metaEl.textContent = loadFailed ? '' : copy.loading;
      root.replaceChildren(
        el('div', `bench-status${loadFailed ? ' is-error' : ''}`, loadFailed ? copy.error : copy.loading)
      );
      return;
    }

    renderDeviceMeta(metaEl, data, copy);

    const frag = document.createDocumentFragment();

    const kpis = renderKpiStrip(data, copy);
    if (kpis) frag.appendChild(kpis);

    const win = renderTimelineWindow(data, copy, uiState, onMutate);
    if (win) frag.appendChild(win);

    const grid = renderBreakdownGrid(data, copy);
    if (grid) frag.appendChild(grid);

    root.replaceChildren(frag);

    if (kpis) {
      cleanupKpiAnim = setupKpiRollAnimation(kpis, uiState, onMutate);
    }
    if (win) {
      win._benchStartWatch?.();
      cleanupChartAnim = () => win._benchDestroy?.();
    }

    // Subtle pointer specular highlight on the single native window surface
    if (
      window.matchMedia('(pointer: fine)').matches &&
      !window.matchMedia('(prefers-reduced-motion: reduce)').matches
    ) {
      root.querySelectorAll('.bench-window').forEach((card) => {
        card.classList.add('has-specular');
        card.addEventListener(
          'pointermove',
          (e) => {
            const r = card.getBoundingClientRect();
            card.style.setProperty('--mx', `${(e.clientX - r.left).toFixed(0)}px`);
            card.style.setProperty('--my', `${(e.clientY - r.top).toFixed(0)}px`);
          },
          { passive: true }
        );
      });
    }

    onRendered?.();
  }

  async function load() {
    render();
    try {
      const res = await fetch(withBase('assets/benchmarks.json'), { cache: 'no-cache' });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const json = await res.json();
      if (!json || typeof json !== 'object' || !json.scenes) {
        throw new Error('Invalid benchmarks payload');
      }
      data = json;
      loadFailed = false;
      render();
    } catch {
      loadFailed = true;
      render();
    }
  }

  load();

  return {
    setLang() {
      render();
    },
    reload: load,
  };
}
