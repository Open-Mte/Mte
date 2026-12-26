// MTE Download Page — Interactive Controller + Real-Time WebGL Shaders
import { initDownloadShaders } from './download-shader.js';
import {
  STORAGE_THEME,
  initHeaderScroll,
  initLangMenu,
  initSkipIntroLinks,
} from './site-chrome.js';

function getSystemDark() {
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

function resolveTheme(pref) {
  if (pref === 'light' || pref === 'dark') return pref;
  return getSystemDark() ? 'dark' : 'light';
}

function detectOS() {
  const ua = navigator.userAgent || '';
  const platform = navigator.platform || '';
  if (/Win/i.test(platform) || /Windows/i.test(ua)) return 'win';
  if (/Linux/i.test(platform) || /Linux/i.test(ua)) return 'linux';
  return 'mac';
}

function initSpecularCards() {
  if (
    !window.matchMedia('(pointer: fine)').matches ||
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  ) {
    return;
  }

  document.querySelectorAll('.has-specular').forEach((card) => {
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

function initReveals() {
  const targets = Array.from(document.querySelectorAll('[data-reveal]'));
  if (!targets.length) return;

  if (
    window.matchMedia('(prefers-reduced-motion: reduce)').matches ||
    typeof IntersectionObserver !== 'function'
  ) {
    targets.forEach((el) => el.classList.add('is-revealed'));
    return;
  }

  const io = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        if (!entry.isIntersecting) return;
        const el = entry.target;
        const delay = Number(el.dataset.revealDelay) || 0;
        if (delay > 0) {
          window.setTimeout(() => el.classList.add('is-revealed'), delay);
        } else {
          el.classList.add('is-revealed');
        }
        io.unobserve(el);
      });
    },
    { threshold: 0.01, rootMargin: '0px 0px 80px 0px' }
  );

  targets.forEach((el) => {
    const r = el.getBoundingClientRect();
    if (r.top < window.innerHeight + 60) {
      el.classList.add('is-revealed');
    } else {
      io.observe(el);
    }
  });
}

function bootstrap() {
  const detectedOS = detectOS();

  let themePref = 'system';
  try {
    themePref = localStorage.getItem(STORAGE_THEME) || 'system';
  } catch {
    /* ignore */
  }
  if (themePref !== 'light' && themePref !== 'dark' && themePref !== 'system') {
    themePref = 'system';
  }

  let shaderCtl = null;

  function applyTheme(pref, persist = true) {
    themePref = pref;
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
    if (shaderCtl) shaderCtl.setTheme(resolved === 'dark');
  }

  applyTheme(themePref, false);
  shaderCtl = initDownloadShaders(resolveTheme(themePref) === 'dark', detectedOS);

  document.querySelectorAll('[data-theme-btn]').forEach((btn) => {
    btn.addEventListener('click', () => applyTheme(btn.dataset.themeBtn, true));
  });

  window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
    if (themePref === 'system') applyTheme('system', false);
  });

  initHeaderScroll();
  initLangMenu();
  initSkipIntroLinks();
  initSpecularCards();
  initReveals();

  // Detected OS dot in switcher
  document.querySelectorAll('[data-detected-dot]').forEach((dot) => {
    dot.hidden = dot.dataset.detectedDot !== detectedOS;
  });

  // Interactive Spotlight Download Stage
  const stage = document.getElementById('dlp-stage');
  let manifest = null;
  try {
    manifest = stage?.dataset.manifest ? JSON.parse(stage.dataset.manifest) : null;
  } catch {
    manifest = null;
  }

  const osTabs = Array.from(document.querySelectorAll('[data-stage-tab]'));
  const osOrder = ['mac', 'win', 'linux'];
  const slider = document.getElementById('dlp-os-slider');
  const stageBody = document.getElementById('dlp-stage-body');
  const reqEl = document.getElementById('stage-os-req');
  const archContainer = document.getElementById('stage-arch-pills');
  const primaryBtn = document.getElementById('stage-primary-btn');
  const primaryMorph = document.getElementById('stage-primary-morph');
  const primaryLabel = document.getElementById('stage-primary-label');
  const primaryFile = document.getElementById('stage-primary-file');
  const secondaryBtn = document.getElementById('stage-secondary-btn');
  const secondaryLabel = document.getElementById('stage-secondary-label');

  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  const selectedArchByOS = { mac: 0, win: 0, linux: 0 };
  let currentOS = '';
  let osSwapTimer = 0;
  let morphTimer = 0;

  function syncSlider(activeBtn) {
    if (!slider || !activeBtn) return;
    const switcher = activeBtn.parentElement;
    if (!switcher) return;
    const sr = switcher.getBoundingClientRect();
    const br = activeBtn.getBoundingClientRect();
    const borderLeft = parseFloat(window.getComputedStyle(switcher).borderLeftWidth) || 0;
    const x = br.left - sr.left - borderLeft;
    slider.style.width = `${br.width}px`;
    slider.style.transform = `translate3d(${x.toFixed(1)}px, 0, 0)`;
  }

  function applySecondaryButton(opt) {
    if (!secondaryBtn) return;
    if (opt.secondaryHref) {
      secondaryBtn.classList.remove('is-gone');
      secondaryBtn.setAttribute('aria-hidden', 'false');
      secondaryBtn.tabIndex = 0;
      secondaryBtn.href = opt.secondaryHref;
      if (secondaryLabel) secondaryLabel.textContent = opt.secondaryLabel;
    } else {
      secondaryBtn.classList.add('is-gone');
      secondaryBtn.setAttribute('aria-hidden', 'true');
      secondaryBtn.tabIndex = -1;
    }
  }

  function applyArchOption(opt, animate = false) {
    if (!opt) return;
    const commit = () => {
      if (primaryBtn) primaryBtn.href = opt.primaryHref;
      if (primaryLabel) primaryLabel.textContent = opt.primaryLabel;
      if (primaryFile) primaryFile.textContent = opt.primaryFile;
      applySecondaryButton(opt);
    };

    if (!animate || reducedMotion || !primaryMorph) {
      commit();
      return;
    }

    window.clearTimeout(morphTimer);
    primaryMorph.classList.remove('is-morph-in');
    primaryMorph.classList.add('is-morph-out');
    applySecondaryButton(opt);

    morphTimer = window.setTimeout(() => {
      commit();
      primaryMorph.classList.remove('is-morph-out');
      void primaryMorph.offsetWidth;
      primaryMorph.classList.add('is-morph-in');
    }, 120);
  }

  function renderOSContent(osKey, stagger = false) {
    const info = manifest[osKey];
    if (!info) return;

    if (reqEl) reqEl.textContent = info.req;

    if (archContainer) {
      const activeIdx = selectedArchByOS[osKey] || 0;
      archContainer.replaceChildren();
      info.options.forEach((opt, idx) => {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = idx === activeIdx ? 'dlp-arch-pill is-active' : 'dlp-arch-pill';
        if (stagger && !reducedMotion) {
          btn.classList.add('is-stagger-in');
          btn.style.setProperty('--pill-delay', `${idx * 45}ms`);
        }
        btn.setAttribute('aria-pressed', String(idx === activeIdx));
        btn.dataset.archId = opt.id;

        const strong = document.createElement('strong');
        strong.textContent = opt.label;
        const sub = document.createElement('span');
        sub.textContent = opt.sub;
        btn.append(strong, sub);

        btn.addEventListener('click', () => {
          if (selectedArchByOS[osKey] === idx) return;
          selectedArchByOS[osKey] = idx;
          archContainer.querySelectorAll('.dlp-arch-pill').forEach((el, j) => {
            el.classList.toggle('is-active', j === idx);
            el.setAttribute('aria-pressed', String(j === idx));
          });
          applyArchOption(opt, true);
          if (shaderCtl) shaderCtl.triggerPulse();
        });

        archContainer.appendChild(btn);
      });
      applyArchOption(info.options[activeIdx] || info.options[0], false);
    }
  }

  function selectOS(osKey, interactive = false) {
    if (!manifest || !manifest[osKey]) return;
    const prevOS = currentOS;
    if (interactive && osKey === prevOS) return;
    currentOS = osKey;

    if (stage) stage.dataset.stageOs = osKey;
    if (shaderCtl) shaderCtl.setOS(osKey, interactive);

    let activeTabBtn = null;
    osTabs.forEach((btn) => {
      const isActive = btn.dataset.stageTab === osKey;
      btn.classList.toggle('is-active', isActive);
      btn.setAttribute('aria-selected', String(isActive));
      if (isActive) activeTabBtn = btn;
    });
    syncSlider(activeTabBtn);

    if (!interactive || reducedMotion || !stageBody) {
      renderOSContent(osKey, false);
      return;
    }

    const dirRight = osOrder.indexOf(osKey) > osOrder.indexOf(prevOS);
    const exitCls = dirRight ? 'is-exiting-left' : 'is-exiting-right';
    const enterCls = dirRight ? 'is-entering-left' : 'is-entering-right';

    window.clearTimeout(osSwapTimer);
    stageBody.classList.remove('is-entering-left', 'is-entering-right', 'is-exiting-left', 'is-exiting-right');
    stageBody.classList.add(exitCls);

    osSwapTimer = window.setTimeout(() => {
      renderOSContent(osKey, true);
      stageBody.classList.remove(exitCls);
      void stageBody.offsetWidth;
      stageBody.classList.add(enterCls);
    }, 150);
  }

  osTabs.forEach((btn) => {
    btn.addEventListener('click', () => selectOS(btn.dataset.stageTab, true));
  });

  // Support URL hash #mac / #win / #linux on load
  const initialHash = window.location.hash.replace('#', '');
  if (initialHash === 'mac' || initialHash === 'win' || initialHash === 'linux') {
    selectOS(initialHash, false);
  } else {
    selectOS(detectedOS, false);
  }

  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(() => {
      const activeBtn = osTabs.find((b) => b.classList.contains('is-active'));
      syncSlider(activeBtn);
    });
  }

  window.addEventListener(
    'resize',
    () => {
      const activeBtn = osTabs.find((b) => b.classList.contains('is-active'));
      syncSlider(activeBtn);
    },
    { passive: true }
  );

  initChangelogTimeline();
}

function initChangelogTimeline() {
  const releases = Array.from(document.querySelectorAll('.dlp-tl-release'));
  if (!releases.length) return;

  const filterBtns = Array.from(document.querySelectorAll('[data-cat-filter]'));
  const collapseAllBtn = document.getElementById('dlp-tl-collapse-all');

  function setExpanded(rel, expanded) {
    rel.dataset.expanded = String(expanded);
    const btn = rel.querySelector('[data-tl-toggle]');
    if (btn) btn.setAttribute('aria-expanded', String(expanded));
  }

  function syncCollapseAllLabel() {
    if (!collapseAllBtn) return;
    const visible = releases.filter((r) => !r.hidden);
    const anyExpanded = visible.some((r) => r.dataset.expanded !== 'false');
    const labelSpan = collapseAllBtn.querySelector('span');
    if (labelSpan) {
      labelSpan.textContent = anyExpanded
        ? collapseAllBtn.dataset.labelCollapse || '全部收起'
        : collapseAllBtn.dataset.labelExpand || '全部展开';
    }
    collapseAllBtn.dataset.nextState = anyExpanded ? 'collapse' : 'expand';
  }

  // Per-version smooth accordion toggle
  releases.forEach((rel) => {
    const toggleBtn = rel.querySelector('[data-tl-toggle]');
    if (!toggleBtn) return;
    toggleBtn.addEventListener('click', () => {
      const expanded = rel.dataset.expanded !== 'false';
      setExpanded(rel, !expanded);
      syncCollapseAllLabel();
    });
  });

  // Expand / Collapse all toggle
  if (collapseAllBtn) {
    collapseAllBtn.addEventListener('click', () => {
      const expand = collapseAllBtn.dataset.nextState === 'expand';
      releases.forEach((rel) => {
        if (!rel.hidden) setExpanded(rel, expand);
      });
      syncCollapseAllLabel();
    });
    syncCollapseAllLabel();
  }

  // Category filter (All / Added / Changed / Fixed)
  filterBtns.forEach((btn) => {
    btn.addEventListener('click', () => {
      const tone = btn.dataset.catFilter || 'all';
      filterBtns.forEach((b) => {
        const active = b.dataset.catFilter === tone;
        b.classList.toggle('is-active', active);
        b.setAttribute('aria-selected', String(active));
      });

      releases.forEach((rel) => {
        const groups = Array.from(rel.querySelectorAll('[data-cl-tone]'));
        let matchCount = 0;
        groups.forEach((group) => {
          const match = tone === 'all' || group.dataset.clTone === tone;
          group.hidden = !match;
          if (match) matchCount++;
        });
        rel.hidden = matchCount === 0;
        if (matchCount > 0 && tone !== 'all') {
          setExpanded(rel, true);
        }
      });
      syncCollapseAllLabel();
    });
  });

  // Copy direct #vX.Y.Z anchor link
  document.querySelectorAll('[data-copy-anchor]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const hash = `#${btn.dataset.copyAnchor}`;
      const url = `${window.location.origin}${window.location.pathname}${hash}`;
      navigator.clipboard?.writeText(url).catch(() => {});
      window.history.replaceState(null, '', hash);
      btn.textContent = btn.dataset.labelCopied || '✓';
      btn.classList.add('is-copied');
      window.clearTimeout(btn._tid);
      btn._tid = window.setTimeout(() => {
        btn.textContent = '#';
        btn.classList.remove('is-copied');
      }, 1400);
    });
  });

  // Auto-expand targeted version when clicking #v0.1.4 anchor
  const expandTargeted = () => {
    const id = window.location.hash.replace('#', '');
    if (!id) return;
    const target = document.getElementById(id);
    if (target && target.classList.contains('dlp-tl-release')) {
      setExpanded(target, true);
      syncCollapseAllLabel();
    }
  };
  window.addEventListener('hashchange', expandTargeted);
  expandTargeted();

  // Scroll-synced glowing active node on timeline spine
  if (typeof IntersectionObserver === 'function') {
    const visibleSet = new Set();
    const io = new IntersectionObserver(
      (entries) => {
        entries.forEach((entry) => {
          if (entry.isIntersecting) visibleSet.add(entry.target);
          else visibleSet.delete(entry.target);
        });
        const topMost = releases.find((r) => !r.hidden && visibleSet.has(r));
        if (topMost) {
          releases.forEach((r) => r.classList.toggle('is-active-release', r === topMost));
        }
      },
      { rootMargin: '-18% 0px -60% 0px', threshold: 0.01 }
    );
    releases.forEach((r) => io.observe(r));
  }
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', bootstrap);
} else {
  bootstrap();
}
