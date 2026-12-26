// Shared site chrome behaviors: sticky header blur, language dropdown menu,
// theme preference syncing, and smooth internal navigation flags.

export const STORAGE_THEME = 'mte-site-theme';
export const STORAGE_LANG = 'mte-site-lang';
const SKIP_INTRO_KEY = 'mte-skip-intro';

export function getPageLang() {
  const raw = (document.documentElement.lang || '').toLowerCase();
  return raw === 'en' || raw.startsWith('en-') ? 'en' : 'zh-CN';
}

export function detectBrowserLang() {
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

export function initHeaderScroll() {
  const nav = document.getElementById('site-nav');
  if (!nav) return;

  const sync = () => {
    nav.classList.toggle('is-scrolled', (window.scrollY || 0) > 12);
  };

  sync();
  window.addEventListener('scroll', sync, { passive: true });
}

export function initSkipIntroLinks() {
  document.querySelectorAll('[data-skip-intro-link]').forEach((el) => {
    el.addEventListener('click', () => {
      try {
        sessionStorage.setItem(SKIP_INTRO_KEY, '1');
      } catch {
        /* ignore */
      }
    });
  });
}

export function initLangMenu() {
  const menu = document.getElementById('lang-menu');
  const toggle = document.getElementById('lang-toggle');
  if (!menu || !toggle) return;

  const currentLang = getPageLang();
  const zhHref = menu.dataset.zhHref || '/';
  const enHref = menu.dataset.enHref || '/en/';
  const options = Array.from(menu.querySelectorAll('[data-lang-choice]'));

  function getActiveChoice() {
    let saved = '';
    try {
      saved = localStorage.getItem(STORAGE_LANG) || '';
    } catch {
      /* ignore */
    }
    if (saved === 'en' || saved === 'zh-CN' || saved === 'auto') {
      if (saved === 'en' && currentLang !== 'en') return currentLang;
      if (saved === 'zh-CN' && currentLang !== 'zh-CN') return currentLang;
      return saved;
    }
    return detectBrowserLang() === currentLang ? 'auto' : currentLang;
  }

  function syncChecked(choice) {
    options.forEach((opt) => {
      opt.setAttribute('aria-checked', String(opt.dataset.langChoice === choice));
    });
  }

  function setOpen(open) {
    menu.classList.toggle('is-open', open);
    toggle.setAttribute('aria-expanded', String(open));
  }

  function navigateToLocale(targetLang) {
    const baseHref = targetLang === 'en' ? enHref : zhHref;
    const cleanHref = baseHref.split('#')[0];
    const hash = window.location.hash || '';
    try {
      sessionStorage.setItem(SKIP_INTRO_KEY, '1');
    } catch {
      /* ignore */
    }
    window.location.assign(`${cleanHref}${hash}`);
  }

  syncChecked(getActiveChoice());

  toggle.addEventListener('click', (e) => {
    e.stopPropagation();
    setOpen(!menu.classList.contains('is-open'));
  });

  options.forEach((opt) => {
    opt.addEventListener('click', (e) => {
      const choice = opt.dataset.langChoice || 'auto';
      try {
        localStorage.setItem(STORAGE_LANG, choice);
      } catch {
        /* ignore */
      }
      syncChecked(choice);
      setOpen(false);

      const targetLang = choice === 'auto' ? detectBrowserLang() : choice;
      if (targetLang === currentLang) {
        e.preventDefault();
        return;
      }

      if (opt instanceof HTMLAnchorElement) {
        try {
          sessionStorage.setItem(SKIP_INTRO_KEY, '1');
        } catch {
          /* ignore */
        }
        if (window.location.hash) {
          const cleanHref = (opt.getAttribute('href') || '').split('#')[0];
          opt.setAttribute('href', `${cleanHref}${window.location.hash}`);
        }
      } else {
        e.preventDefault();
        navigateToLocale(targetLang);
      }
    });
  });

  document.addEventListener('click', (e) => {
    if (!menu.contains(e.target)) {
      setOpen(false);
    }
  });

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && menu.classList.contains('is-open')) {
      setOpen(false);
      toggle.focus();
    }
  });
}
