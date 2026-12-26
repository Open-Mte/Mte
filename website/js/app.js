// MTE Official Website — Main Interactive Controller
import { I18N } from './i18n.js';
import { initShaders } from './shader.js';
import { initDraftingReveals } from './reveal.js';
import { initParticleScroll } from './particle-scroll.js';
import { initIntroParticleSplash } from './intro-shader.js';
import { initBenchmarks } from './benchmarks.js';

const STORAGE_THEME = 'mte-site-theme';
const STORAGE_LANG = 'mte-site-lang';

const DEFAULT_RELEASE = {
  version: '0.1.1',
  date: '2026-12-22',
  goVersion: '1.27.3',
  mygoVersion: 'v1.0.0-beta.14',
  changelogUrl: 'https://github.com/Open-Mte/Mte/blob/main/CHANGELOG.md',
  items: null,
};

const state = {
  themePref: 'system',
  lang: 'zh-CN',
  release: { ...DEFAULT_RELEASE },
  shaderCtl: null,
  particleCtl: null,
  benchmarksCtl: null,
  appearanceTimer: 0,
  appearanceMode: 'system',
  appearanceAuto: true,
  activeTab: 'code',
};

function formatTemplate(text) {
  const rel = state.release || DEFAULT_RELEASE;
  return text
    .replaceAll('{version}', rel.version)
    .replaceAll('{goVersion}', rel.goVersion)
    .replaceAll('{mygoVersion}', rel.mygoVersion);
}

function appendInlineCode(parent, text) {
  const parts = String(text).split(/`([^`]+)`/g);
  parts.forEach((part, index) => {
    if (!part) return;
    if (index % 2 === 1) {
      const code = document.createElement('code');
      code.textContent = part;
      parent.appendChild(code);
    } else {
      parent.appendChild(document.createTextNode(part));
    }
  });
}

function applyReleaseData() {
  const rel = state.release || DEFAULT_RELEASE;
  const mygoShort = rel.mygoVersion.replace(/^v[\d.]+-/, '');
  const goMinor = rel.goVersion.split('.').slice(0, 2).join('.');

  const slotValues = {
    version: rel.version,
    mteBadge: `MTE ${rel.version}`,
    goBadge: `Go ${rel.goVersion}`,
    goMinor: `Go ${goMinor}`,
    mygoBadge: `MyGo ${mygoShort}`,
    gitBranchVer: `v${rel.version} · main`,
    qsHead: `Quick Start · Go ${rel.goVersion}`,
  };
  document.querySelectorAll('[data-rel]').forEach((el) => {
    const val = slotValues[el.dataset.rel];
    if (val !== undefined) el.textContent = val;
  });

  const dateEl = document.getElementById('rel-changelog-date');
  if (dateEl && rel.date) dateEl.textContent = rel.date;

  const linkEl = document.getElementById('rel-changelog-link');
  if (linkEl && rel.changelogUrl) linkEl.href = rel.changelogUrl;

  const listEl = document.getElementById('rel-changelog-list');
  if (listEl && Array.isArray(rel.items) && rel.items.length > 0) {
    listEl.replaceChildren();
    rel.items.forEach((item) => {
      const li = document.createElement('li');
      appendInlineCode(li, typeof item === 'string' ? item : item.text || '');
      listEl.appendChild(li);
    });
  }

  fitChangelogItems();
}

function fitChangelogItems() {
  const listEl = document.getElementById('rel-changelog-list');
  if (!listEl) return;

  const items = Array.from(listEl.children);
  if (items.length === 0) return;

  items.forEach((li) => {
    li.hidden = false;
  });

  const cs = window.getComputedStyle(listEl);
  const padBottom = parseFloat(cs.paddingBottom) || 0;
  const maxHeight = parseFloat(cs.maxHeight);
  const available = Number.isFinite(maxHeight) && maxHeight > 0
    ? Math.min(listEl.clientHeight, maxHeight)
    : listEl.clientHeight;
  if (available <= 0) return;

  const limit = available - padBottom + 0.5;
  let visible = 0;
  for (const li of items) {
    if (visible === 0 || li.offsetTop + li.offsetHeight <= limit) {
      li.hidden = false;
      visible++;
    } else {
      li.hidden = true;
    }
  }
}

function initChangelogFit() {
  let raf = 0;
  const schedule = () => {
    if (raf) return;
    raf = window.requestAnimationFrame(() => {
      raf = 0;
      fitChangelogItems();
    });
  };

  window.addEventListener('resize', schedule, { passive: true });
  if (typeof ResizeObserver === 'function') {
    const ro = new ResizeObserver(schedule);
    const abilities = document.querySelector('#releases .abilities-col');
    const pre = document.querySelector('#releases .code-card pre');
    if (abilities) ro.observe(abilities);
    if (pre) ro.observe(pre);
  }
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(schedule);
  }
  schedule();
}

async function loadReleaseData() {
  try {
    const res = await fetch('./data/release.json', { cache: 'no-cache' });
    if (!res.ok) return;
    const data = await res.json();
    if (!data || typeof data.version !== 'string') return;

    state.release = {
      ...DEFAULT_RELEASE,
      ...data,
    };
    applyReleaseData();
    applyLang(state.lang, false);
    window.dispatchEvent(new Event('resize'));
  } catch {
    // Keep static HTML / i18n fallback when offline or unavailable
  }
}

function getSystemDark() {
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

function resolveTheme(pref) {
  if (pref === 'light' || pref === 'dark') return pref;
  return getSystemDark() ? 'dark' : 'light';
}

function applyTheme(pref, persist = true) {
  state.themePref = pref;
  const resolved = resolveTheme(pref);
  document.documentElement.dataset.theme = pref;
  document.documentElement.dataset.resolvedTheme = resolved;

  if (persist) {
    try {
      localStorage.setItem(STORAGE_THEME, pref);
    } catch {
      /* ignore */
    }
  }

  document.querySelectorAll('[data-theme-btn]').forEach((btn) => {
    btn.setAttribute('aria-pressed', String(btn.dataset.themeBtn === pref));
  });

  if (state.shaderCtl) state.shaderCtl.setTheme(resolved === 'dark');
  if (state.particleCtl) state.particleCtl.setTheme(resolved === 'dark');
}

function applyLang(lang, persist = true) {
  const target = I18N[lang] ? lang : 'zh-CN';
  state.lang = target;
  document.documentElement.lang = target === 'zh-CN' ? 'zh-CN' : 'en';

  const dict = I18N[target];
  document.title = dict.metaTitle;
  const metaDesc = document.querySelector('meta[name="description"]');
  if (metaDesc) metaDesc.setAttribute('content', dict.metaDesc);

  document.querySelectorAll('[data-i18n]').forEach((el) => {
    const key = el.dataset.i18n;
    if (dict[key] !== undefined) el.textContent = formatTemplate(dict[key]);
  });

  document.querySelectorAll('[data-i18n-placeholder]').forEach((el) => {
    const key = el.dataset.i18nPlaceholder;
    if (dict[key] !== undefined) el.setAttribute('placeholder', dict[key]);
  });

  if (persist) {
    try {
      localStorage.setItem(STORAGE_LANG, target);
    } catch {
      /* ignore */
    }
  }

  updateDetectedOS();
  syncStatusBarMode(state.activeTab);
  fitChangelogItems();
  if (state.benchmarksCtl) state.benchmarksCtl.setLang(target);
  if (state.particleCtl) state.particleCtl.rebuild();
}

function initHeaderScroll() {
  const nav = document.getElementById('site-nav');
  if (!nav) return;

  const sync = () => {
    nav.classList.toggle('is-scrolled', (window.scrollY || 0) > 12);
  };

  sync();
  window.addEventListener('scroll', sync, { passive: true });
}

function showMockToast(text) {
  const toast = document.getElementById('mock-toast');
  if (!toast) return;
  toast.textContent = text;
  toast.classList.add('is-show');
  window.clearTimeout(toast._tid);
  toast._tid = window.setTimeout(() => toast.classList.remove('is-show'), 2100);
}

function syncStatusBarMode(tabId) {
  const codeStatus = document.getElementById('status-code-group');
  const readonlyStatus = document.getElementById('status-readonly-group');
  const readonlyLabel = document.getElementById('status-readonly-label');
  const fileSize = document.getElementById('status-file-size');
  const dict = I18N[state.lang];

  if (!codeStatus || !readonlyStatus) return;

  if (tabId === 'diff') {
    codeStatus.style.display = 'none';
    readonlyStatus.style.display = 'inline-flex';
    if (readonlyLabel) readonlyLabel.textContent = dict['mock.statusReadOnlyDiff'];
    if (fileSize) fileSize.style.display = 'none';
  } else if (tabId === 'preview') {
    codeStatus.style.display = 'none';
    readonlyStatus.style.display = 'inline-flex';
    if (readonlyLabel) readonlyLabel.textContent = dict['mock.statusMdPreview'];
    if (fileSize) {
      fileSize.style.display = '';
      fileSize.textContent = '4.38 KiB';
    }
  } else {
    codeStatus.style.display = 'flex';
    readonlyStatus.style.display = 'none';
    if (fileSize) {
      fileSize.style.display = '';
      fileSize.textContent = '3.66 KiB';
    }
  }
}

function initInteractiveWorkbench() {
  const mteBody = document.getElementById('mte-body');
  const mteMain = document.getElementById('mte-main');
  const railBtns = document.querySelectorAll('[data-rail-target]');
  const panes = document.querySelectorAll('[data-sidebar-pane]');
  const sidebarBtn = document.getElementById('toggle-sidebar-btn');
  const termDrawer = document.getElementById('mock-terminal');
  const termToggle = document.getElementById('toggle-terminal-btn');
  const rightBtn = document.getElementById('toggle-right-btn');
  const maxBottomBtn = document.getElementById('max-bottom-btn');
  const hoverCard = document.getElementById('lsp-hover-card');

  // Activity bar switching (clicking active panel toggles sidebar collapse, matching real MTE)
  railBtns.forEach((btn) => {
    btn.addEventListener('click', () => {
      const target = btn.dataset.railTarget;
      const isAlreadySelected = btn.getAttribute('aria-selected') === 'true';
      const isCollapsed = mteBody?.classList.contains('sidebar-collapsed');

      if (isAlreadySelected && !isCollapsed) {
        mteBody?.classList.add('sidebar-collapsed');
        sidebarBtn?.setAttribute('aria-pressed', 'false');
        return;
      }

      mteBody?.classList.remove('sidebar-collapsed');
      sidebarBtn?.setAttribute('aria-pressed', 'true');
      railBtns.forEach((b) => b.setAttribute('aria-selected', String(b === btn)));
      panes.forEach((p) => p.classList.toggle('is-active', p.dataset.sidebarPane === target));
    });
  });

  // Titlebar 3 layout buttons (Primary Sidebar / Bottom Panel / Secondary Sidebar)
  if (sidebarBtn && mteBody) {
    sidebarBtn.addEventListener('click', () => {
      const collapsed = mteBody.classList.toggle('sidebar-collapsed');
      sidebarBtn.setAttribute('aria-pressed', String(!collapsed));
    });
  }

  if (termToggle && termDrawer) {
    termToggle.addEventListener('click', () => {
      const open = termDrawer.classList.toggle('is-open');
      mteMain?.classList.toggle('panel-closed', !open);
      if (!open) {
        mteMain?.classList.remove('panel-maximized');
        maxBottomBtn?.setAttribute('aria-pressed', 'false');
      }
      termToggle.setAttribute('aria-pressed', String(open));
    });
  }

  const closeBottomBtn = document.getElementById('close-bottom-btn');
  if (closeBottomBtn && termDrawer && termToggle) {
    closeBottomBtn.addEventListener('click', () => {
      termDrawer.classList.remove('is-open');
      mteMain?.classList.add('panel-closed');
      mteMain?.classList.remove('panel-maximized');
      maxBottomBtn?.setAttribute('aria-pressed', 'false');
      termToggle.setAttribute('aria-pressed', 'false');
    });
  }

  if (maxBottomBtn && mteMain) {
    maxBottomBtn.addEventListener('click', () => {
      const max = mteMain.classList.toggle('panel-maximized');
      maxBottomBtn.setAttribute('aria-pressed', String(max));
      maxBottomBtn.style.transform = max ? 'rotate(180deg)' : '';
    });
  }

  if (rightBtn && mteBody) {
    rightBtn.addEventListener('click', () => {
      const open = mteBody.classList.toggle('right-open');
      rightBtn.setAttribute('aria-pressed', String(open));
    });
  }

  // Editor tab switching
  const tabs = document.querySelectorAll('[data-editor-tab]');
  const views = document.querySelectorAll('[data-editor-view]');
  const crumbPath = document.getElementById('crumb-path');
  const crumbIcon = document.getElementById('crumb-icon');
  const crumbFile = document.getElementById('crumb-file');
  const crumbBar = document.getElementById('mte-crumbs');

  const tabMeta = {
    code: { path: 'internal › symbols ›', icon: 'GO', cls: 'ftag go', file: 'markup.go', showCrumbs: true },
    diff: { path: '', icon: '', cls: '', file: '', showCrumbs: false },
    preview: { path: 'MTE ›', icon: 'M↓', cls: 'ftag md', file: 'README.zh-CN.md', showCrumbs: true },
  };

  function activateTab(tabId) {
    state.activeTab = tabId;
    tabs.forEach((t) => t.setAttribute('aria-selected', String(t.dataset.editorTab === tabId)));
    views.forEach((v) => v.classList.toggle('is-active', v.dataset.editorView === tabId));
    document.querySelectorAll('[data-open-tab]').forEach((row) => {
      row.classList.toggle('is-current', row.dataset.openTab === tabId);
    });
    if (crumbBar && tabMeta[tabId]) {
      const m = tabMeta[tabId];
      crumbBar.style.display = m.showCrumbs ? 'flex' : 'none';
      if (crumbPath) crumbPath.textContent = m.path;
      if (crumbIcon) {
        crumbIcon.textContent = m.icon;
        crumbIcon.className = m.cls;
      }
      if (crumbFile) crumbFile.textContent = m.file;
      const symWrap = document.getElementById('crumb-sym-wrap');
      if (symWrap) symWrap.style.display = tabId === 'code' ? 'inline-flex' : 'none';
    }
    const diffTools = document.getElementById('diff-tab-tools');
    if (diffTools) diffTools.style.display = tabId === 'diff' ? 'inline-flex' : 'none';
    syncStatusBarMode(tabId);
  }

  // Clickable code lines updating active highlight & status-bar Ln/Col live
  const codePane = document.getElementById('code-pane');
  const statusPos = document.getElementById('status-pos');
  if (codePane) {
    codePane.querySelectorAll('.code-line[data-line]').forEach((row) => {
      row.addEventListener('click', (e) => {
        if (e.target.closest('#diag-trigger')) return;
        codePane.querySelectorAll('.code-line.is-active-line').forEach((r) => r.classList.remove('is-active-line'));
        row.classList.add('is-active-line');
        const ln = row.dataset.line || '16';
        const col = row.dataset.col || '1';
        if (statusPos) {
          statusPos.textContent = state.lang === 'en' ? `Ln ${ln}, Col ${col}` : `行 ${ln}，列 ${col}`;
        }
      });
    });
  }

  // Draggable Split Panes & Window Height Resizer
  function bindDrag(handle, onMove, onReset) {
    if (!handle) return;
    handle.addEventListener('dblclick', () => onReset?.());
    handle.addEventListener('pointerdown', (e) => {
      e.preventDefault();
      handle.classList.add('is-dragging');
      const startX = e.clientX;
      const startY = e.clientY;
      const move = (ev) => onMove(ev.clientX - startX, ev.clientY - startY, ev);
      const up = () => {
        handle.classList.remove('is-dragging');
        window.removeEventListener('pointermove', move);
        window.removeEventListener('pointerup', up);
      };
      window.addEventListener('pointermove', move);
      window.addEventListener('pointerup', up);
    });
  }

  const splitLeft = document.getElementById('split-left');
  if (splitLeft && mteBody) {
    let baseW = 228;
    splitLeft.addEventListener('pointerdown', () => {
      baseW = parseFloat(getComputedStyle(mteBody).getPropertyValue('--side-w')) || 228;
    });
    bindDrag(
      splitLeft,
      (dx) => {
        const w = Math.max(150, Math.min(340, baseW + dx));
        mteBody.style.setProperty('--side-w', `${Math.round(w)}px`);
      },
      () => mteBody.style.setProperty('--side-w', '228px')
    );
  }

  const splitRight = document.getElementById('split-right');
  if (splitRight && mteBody) {
    let baseW = 192;
    splitRight.addEventListener('pointerdown', () => {
      baseW = parseFloat(getComputedStyle(mteBody).getPropertyValue('--right-w')) || 192;
    });
    bindDrag(
      splitRight,
      (dx) => {
        const w = Math.max(140, Math.min(300, baseW - dx));
        mteBody.style.setProperty('--right-w', `${Math.round(w)}px`);
      },
      () => mteBody.style.setProperty('--right-w', '192px')
    );
  }

  const splitBottom = document.getElementById('split-bottom');
  if (splitBottom && termDrawer) {
    let baseH = 168;
    splitBottom.addEventListener('pointerdown', () => {
      baseH = parseFloat(getComputedStyle(termDrawer).getPropertyValue('--term-h')) || 168;
    });
    bindDrag(
      splitBottom,
      (_, dy) => {
        const h = Math.max(96, Math.min(340, baseH - dy));
        termDrawer.style.setProperty('--term-h', `${Math.round(h)}px`);
      },
      () => termDrawer.style.setProperty('--term-h', '168px')
    );
  }

  const winResize = document.getElementById('mte-win-resize');
  if (winResize && mteBody) {
    let baseH = 648;
    winResize.addEventListener('pointerdown', () => {
      baseH = parseFloat(getComputedStyle(mteBody).getPropertyValue('--body-h')) || 648;
    });
    bindDrag(
      winResize,
      (_, dy) => {
        const h = Math.max(460, Math.min(840, baseH + dy));
        mteBody.style.setProperty('--body-h', `${Math.round(h)}px`);
      },
      () => mteBody.style.setProperty('--body-h', '648px')
    );
  }

  tabs.forEach((tab) => {
    tab.addEventListener('click', () => activateTab(tab.dataset.editorTab));
  });

  document.querySelectorAll('[data-open-tab]').forEach((row) => {
    row.addEventListener('click', () => activateTab(row.dataset.openTab));
  });

  // Bottom panel unified tabs (问题 / 输出 / 终端) + contextual toolbar sync
  const panelTabs = document.querySelectorAll('[data-bottom-tab]');
  const panelBodies = document.querySelectorAll('[data-bottom-body]');
  const panelToolGroups = document.querySelectorAll('[data-bottom-tools]');

  function openBottomTab(id) {
    if (termDrawer && !termDrawer.classList.contains('is-open')) {
      termDrawer.classList.add('is-open');
      mteMain?.classList.remove('panel-closed');
      termToggle?.setAttribute('aria-pressed', 'true');
    }
    panelTabs.forEach((b) => b.classList.toggle('is-active', b.dataset.bottomTab === id));
    panelBodies.forEach((p) => {
      p.style.display = p.dataset.bottomBody === id ? 'block' : 'none';
    });
    panelToolGroups.forEach((g) => {
      g.style.display = g.dataset.bottomTools === id ? 'inline-flex' : 'none';
    });
  }

  panelTabs.forEach((btn) => {
    btn.addEventListener('click', () => openBottomTab(btn.dataset.bottomTab));
  });

  // Problems panel filter toggles (全部 / 错误 / 警告)
  const probWarnGroup = document.getElementById('prob-group-warn');
  const probEmpty = document.getElementById('prob-empty');
  document.querySelectorAll('[data-pf]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const mode = btn.dataset.pf;
      document.querySelectorAll('[data-pf]').forEach((b) => b.classList.toggle('is-on', b === btn));
      const showWarn = mode !== 'err';
      if (probWarnGroup) probWarnGroup.style.display = showWarn ? '' : 'none';
      if (probEmpty) probEmpty.style.display = showWarn ? 'none' : 'block';
    });
  });

  // Diff tab stage button feedback
  document.querySelectorAll('[data-stage-diff]').forEach((btn) => {
    btn.addEventListener('click', () => showMockToast(I18N[state.lang]['mock.staged']));
  });

  // Toggleable LSP Diagnostic Hover Card on clicking the warning squiggle
  const diagTrigger = document.getElementById('diag-trigger');
  if (diagTrigger && hoverCard) {
    diagTrigger.addEventListener('click', (e) => {
      e.stopPropagation();
      hoverCard.classList.toggle('is-open');
    });
    document.addEventListener('click', (e) => {
      if (hoverCard.classList.contains('is-open') && !hoverCard.contains(e.target) && e.target !== diagTrigger) {
        hoverCard.classList.remove('is-open');
      }
    });
  }

  document.querySelectorAll('[data-view-problems]').forEach((btn) => {
    btn.addEventListener('click', () => {
      hoverCard?.classList.remove('is-open');
      openBottomTab('problems');
    });
  });

  // Clickable terminal / problems jump link
  document.querySelectorAll('[data-jump-code]').forEach((link) => {
    link.addEventListener('click', () => {
      activateTab('code');
      showMockToast(I18N[state.lang]['mock.jumpToast']);
    });
  });

  // LSP Diagnostic Copy buttons
  document.querySelectorAll('[data-copy-diag]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const text = 'gopls(UnusedVar): declared and not used: previous (internal/symbols/markup.go:23:9)';
      navigator.clipboard?.writeText(text).catch(() => {});
      showMockToast(I18N[state.lang]['mock.copied']);
    });
  });

  // Quick Open (⌘P) overlay
  const qoOverlay = document.getElementById('quick-open-overlay');
  const qoInput = document.getElementById('quick-open-input');
  const qoItems = Array.from(document.querySelectorAll('.qo-item'));

  function toggleQuickOpen(force) {
    if (!qoOverlay) return;
    const isOpen = force !== undefined ? force : !qoOverlay.classList.contains('is-open');
    qoOverlay.classList.toggle('is-open', isOpen);
    if (isOpen && qoInput) {
      qoInput.value = '';
      filterQuickOpen('');
      window.setTimeout(() => qoInput.focus(), 20);
    }
  }

  function filterQuickOpen(q) {
    const term = q.trim().toLowerCase();
    qoItems.forEach((item) => {
      item.style.display = !term || item.textContent.toLowerCase().includes(term) ? 'flex' : 'none';
    });
  }

  document.querySelectorAll('[data-open-qo]').forEach((el) => {
    el.addEventListener('click', () => toggleQuickOpen(true));
  });

  if (qoOverlay) {
    qoOverlay.addEventListener('click', (e) => {
      if (e.target === qoOverlay) toggleQuickOpen(false);
    });
  }

  if (qoInput) {
    qoInput.addEventListener('input', () => filterQuickOpen(qoInput.value));
  }

  qoItems.forEach((item) => {
    item.addEventListener('click', () => {
      activateTab(item.dataset.qoTab || 'code');
      toggleQuickOpen(false);
    });
  });

  window.addEventListener('keydown', (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'p') {
      const tag = document.activeElement?.tagName;
      if (tag !== 'INPUT' && tag !== 'TEXTAREA') {
        e.preventDefault();
        toggleQuickOpen();
      }
    } else if (e.key === 'Escape' && qoOverlay?.classList.contains('is-open')) {
      toggleQuickOpen(false);
    }
  });
}

function initAppearanceSwitcher() {
  const buttons = Array.from(document.querySelectorAll('[data-appearance-mode]'));
  const previewWin = document.getElementById('appearance-preview');
  if (!buttons.length || !previewWin) return;

  // Mount dual stacked Dark + Light layers plus interactive draggable split handle
  const origHead = previewWin.querySelector('.pv-head');
  const origCode = previewWin.querySelector('.pv-code');
  const origExpr = document.getElementById('pv-mode-expr');
  if (origExpr) origExpr.classList.add('pv-mode-expr');

  if (origHead && origCode && !previewWin.querySelector('.pv-layer')) {
    const darkLayer = document.createElement('div');
    darkLayer.className = 'pv-layer';
    darkLayer.dataset.pvTheme = 'dark';
    darkLayer.append(origHead, origCode);

    const lightLayer = darkLayer.cloneNode(true);
    lightLayer.dataset.pvTheme = 'light';
    lightLayer.setAttribute('aria-hidden', 'true');
    lightLayer.querySelectorAll('[id]').forEach((el) => {
      el.dataset.pvMirror = el.id;
      el.removeAttribute('id');
    });

    const handle = document.createElement('div');
    handle.className = 'pv-split-handle';
    handle.setAttribute('aria-hidden', 'true');
    const knob = document.createElement('div');
    knob.className = 'pv-split-knob';
    knob.textContent = '↔';
    handle.appendChild(knob);

    previewWin.append(darkLayer, lightLayer, handle);
  }

  const labelEls = [
    document.getElementById('pv-mode-label'),
    previewWin.querySelector('[data-pv-mirror="pv-mode-label"]'),
  ].filter(Boolean);
  const exprEls = [
    document.getElementById('pv-mode-expr'),
    previewWin.querySelector('[data-pv-mirror="pv-mode-expr"]'),
  ].filter(Boolean);

  let flashTid = 0;

  function setSplitPercent(pct) {
    const clamped = Math.max(0, Math.min(100, pct));
    previewWin.style.setProperty('--split', `${clamped.toFixed(2)}%`);
  }

  function requestCanvasRepaint(ms = 640) {
    if (state.particleCtl?.mode !== 'html-in-canvas') return;
    const endAt = performance.now() + ms;
    const tick = (now) => {
      state.particleCtl.requestPaint();
      if (now < endAt) requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  }

  function selectAppearance(mode, animateFlash = true) {
    state.appearanceMode = mode;
    buttons.forEach((b) => b.setAttribute('aria-pressed', String(b.dataset.appearanceMode === mode)));
    previewWin.dataset.previewMode = mode;

    const splitMap = { dark: 0, light: 100, system: 34 };
    if (splitMap[mode] !== undefined) setSplitPercent(splitMap[mode]);

    const labelText = `appearance.go · ${mode}`;
    const map = { dark: 'mygo.ThemeDark', light: 'mygo.ThemeLight', system: 'mygo.ThemeSystem' };
    const exprText = map[mode] || 'mygo.ThemeSystem';

    labelEls.forEach((el) => { el.textContent = labelText; });
    exprEls.forEach((el) => { el.textContent = exprText; });

    if (animateFlash) {
      previewWin.classList.add('is-switching');
      window.clearTimeout(flashTid);
      flashTid = window.setTimeout(() => previewWin.classList.remove('is-switching'), 560);
      requestCanvasRepaint(660);
    }
  }

  buttons.forEach((btn) => {
    btn.addEventListener('click', () => {
      selectAppearance(btn.dataset.appearanceMode, true);
    });
  });

  // Live pointer drag-to-compare Light vs Dark across the editor window
  let dragging = false;
  function updateSplitFromPointer(clientX) {
    const rect = previewWin.getBoundingClientRect();
    if (!(rect.width > 0)) return;
    const pct = Math.max(4, Math.min(96, ((clientX - rect.left) / rect.width) * 100));
    setSplitPercent(pct);
    if (state.particleCtl?.mode === 'html-in-canvas') state.particleCtl.requestPaint();
  }

  previewWin.addEventListener('pointerdown', (e) => {
    if (e.button !== 0) return;
    dragging = true;
    previewWin.classList.add('is-dragging');
    if (state.appearanceMode !== 'system') {
      state.appearanceMode = 'system';
      buttons.forEach((b) => b.setAttribute('aria-pressed', String(b.dataset.appearanceMode === 'system')));
      previewWin.dataset.previewMode = 'system';
      labelEls.forEach((el) => { el.textContent = 'appearance.go · system'; });
      exprEls.forEach((el) => { el.textContent = 'mygo.ThemeSystem'; });
    }
    try { previewWin.setPointerCapture(e.pointerId); } catch { /* ignore */ }
    updateSplitFromPointer(e.clientX);
  });

  previewWin.addEventListener('pointermove', (e) => {
    if (!dragging) return;
    updateSplitFromPointer(e.clientX);
  });

  function stopDrag(e) {
    if (!dragging) return;
    dragging = false;
    previewWin.classList.remove('is-dragging');
    try { previewWin.releasePointerCapture(e.pointerId); } catch { /* ignore */ }
  }
  previewWin.addEventListener('pointerup', stopDrag);
  previewWin.addEventListener('pointercancel', stopDrag);

  selectAppearance('system', false);
}

function initCopyButtons() {
  document.querySelectorAll('[data-copy-text]').forEach((btn) => {
    btn.addEventListener('click', () => {
      navigator.clipboard?.writeText(btn.dataset.copyText).catch(() => {});
      btn.textContent = I18N[state.lang]['mock.copied'];
      window.setTimeout(() => {
        btn.textContent = I18N[state.lang]['rel.copyCmd'];
      }, 1500);
    });
  });
}

function updateDetectedOS() {
  const ua = navigator.userAgent || '';
  const platform = navigator.platform || '';
  let osKey = 'mac';

  if (/Win/i.test(platform) || /Windows/i.test(ua)) {
    osKey = 'win';
  } else if (/Linux/i.test(platform) || /Linux/i.test(ua)) {
    osKey = 'linux';
  }

  document.querySelectorAll('[data-os-card]').forEach((card) => {
    card.classList.toggle('is-current-os', card.dataset.osCard === osKey);
  });
}

function detectBrowserLang() {
  const langs = Array.isArray(navigator.languages) && navigator.languages.length
    ? navigator.languages
    : [navigator.language || ''];
  for (const raw of langs) {
    const code = String(raw || '').toLowerCase();
    if (!code) continue;
    if (code === 'zh' || code.startsWith('zh-')) return 'zh-CN';
    if (code === 'en' || code.startsWith('en-')) return 'en';
  }
  return 'en';
}

function bootstrap() {
  let savedTheme = 'system';
  let savedLang = '';
  try {
    savedTheme = localStorage.getItem(STORAGE_THEME) || 'system';
    savedLang = localStorage.getItem(STORAGE_LANG) || '';
  } catch {
    /* ignore */
  }

  if (savedTheme !== 'light' && savedTheme !== 'dark' && savedTheme !== 'system') savedTheme = 'system';
  if (!I18N[savedLang]) savedLang = detectBrowserLang();

  const params = new URLSearchParams(window.location.search);
  const queryLang = (params.get('lang') || '').toLowerCase();
  if (queryLang === 'en' || queryLang.startsWith('en-')) savedLang = 'en';
  if (queryLang === 'zh-cn' || queryLang === 'zh' || queryLang.startsWith('zh-')) savedLang = 'zh-CN';

  applyTheme(savedTheme, false);
  applyLang(savedLang, false);

  const isDarkInit = resolveTheme(savedTheme) === 'dark';
  initIntroParticleSplash(isDarkInit);

  document.querySelectorAll('[data-theme-btn]').forEach((btn) => {
    btn.addEventListener('click', () => applyTheme(btn.dataset.themeBtn, true));
  });

  window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
    if (state.themePref === 'system') applyTheme('system', false);
  });

  const langBtn = document.getElementById('lang-toggle');
  if (langBtn) {
    langBtn.addEventListener('click', () => {
      applyLang(state.lang === 'zh-CN' ? 'en' : 'zh-CN', true);
    });
  }

  initInteractiveWorkbench();
  initAppearanceSwitcher();
  initCopyButtons();
  state.benchmarksCtl = initBenchmarks({
    getLang: () => state.lang,
    onRendered() {
      if (state.particleCtl) state.particleCtl.rebuild();
      window.dispatchEvent(new Event('resize'));
    },
    onMutate() {
      if (state.particleCtl?.mode === 'html-in-canvas') {
        state.particleCtl.requestPaint();
      }
    },
  });
  state.particleCtl = initParticleScroll({
    onActivityChange(active) {
      if (state.shaderCtl) state.shaderCtl.setCtaPaused(active);
    },
  });
  state.shaderCtl = initShaders(isDarkInit);
  initHeaderScroll();
  initDraftingReveals();
  initChangelogFit();
  loadReleaseData();
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', bootstrap);
} else {
  bootstrap();
}
