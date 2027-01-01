// MTE Privacy Page — Theme, Chrome, Mobile TOC Auto-Close & Active TOC Spy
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

function initMobileToc() {
  const details = document.querySelector('.prp-mobile-toc');
  if (!details) return;
  details.querySelectorAll('a[href^="#"]').forEach((link) => {
    link.addEventListener('click', () => {
      details.removeAttribute('open');
    });
  });
}

function initTocSpy() {
  const links = Array.from(document.querySelectorAll('.prp-toc a[href^="#"]'));
  if (!links.length) return;

  const sections = links
    .map((link) => {
      const id = (link.getAttribute('href') || '').slice(1);
      const el = id ? document.getElementById(id) : null;
      return el ? { id, el, link } : null;
    })
    .filter(Boolean);

  if (!sections.length) return;

  const setActive = (id) => {
    sections.forEach((item) => {
      const on = item.id === id;
      item.link.classList.toggle('is-active', on);
      if (on) {
        item.link.setAttribute('aria-current', 'true');
      } else {
        item.link.removeAttribute('aria-current');
      }
    });
  };

  let ticking = false;
  const update = () => {
    ticking = false;
    const offset = 136;
    let current = sections[0].id;
    for (const item of sections) {
      if (item.el.getBoundingClientRect().top <= offset) {
        current = item.id;
      } else {
        break;
      }
    }
    setActive(current);
  };

  update();
  window.addEventListener(
    'scroll',
    () => {
      if (!ticking) {
        ticking = true;
        window.requestAnimationFrame(update);
      }
    },
    { passive: true }
  );
}

function bootstrap() {
  let themePref = 'system';
  try {
    themePref = localStorage.getItem(STORAGE_THEME) || 'system';
  } catch {
    /* ignore */
  }
  if (themePref !== 'light' && themePref !== 'dark' && themePref !== 'system') {
    themePref = 'system';
  }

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
  }

  applyTheme(themePref, false);

  document.querySelectorAll('[data-theme-btn]').forEach((btn) => {
    btn.addEventListener('click', () => applyTheme(btn.dataset.themeBtn, true));
  });

  window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
    if (themePref === 'system') applyTheme('system', false);
  });

  initHeaderScroll();
  initLangMenu();
  initSkipIntroLinks();
  initMobileToc();
  initTocSpy();
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', bootstrap);
} else {
  bootstrap();
}
