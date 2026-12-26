// MTE Official Website — Zero-Layout-Thrash Scroll Choreography & Pointer Craft
// All element offsets are pre-cached on init/resize so scroll RAF does ZERO
// getBoundingClientRect() calls and runs cleanly on the GPU compositor at 60fps.

export function initDraftingReveals() {
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  const revealNodes = Array.from(document.querySelectorAll('[data-reveal]'));
  const seams = Array.from(document.querySelectorAll('.ribbon-seam'));

  if (reduced || !('IntersectionObserver' in window)) {
    revealNodes.forEach((el) => el.classList.add('is-revealed'));
    seams.forEach((s) => s.classList.add('is-lit'));
    const vw = window.innerWidth;
    syncRibbonTrack(document.getElementById('kr-top'), vw);
    syncRibbonTrack(document.getElementById('kr-bot'), vw);
    return;
  }

  const observer = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        if (!entry.isIntersecting) return;
        const el = entry.target;
        observer.unobserve(el);

        const delay = Number(el.dataset.revealDelay || 0);
        window.setTimeout(() => {
          el.classList.add('is-revealed');
          triggerCardDramas(el);
        }, delay);
      });
    },
    { threshold: 0.1, rootMargin: '0px 0px -4% 0px' }
  );

  revealNodes.forEach((el) => observer.observe(el));

  const seamObserver = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        if (!entry.isIntersecting) return;
        entry.target.classList.add('is-lit');
        seamObserver.unobserve(entry.target);
      });
    },
    { threshold: 0.35 }
  );
  seams.forEach((s) => seamObserver.observe(s));

  initScrollChoreography();
  initPointerCraft();
}

function triggerCardDramas(el) {
  const typedCmd = el.querySelector('#typed-term-cmd');
  if (typedCmd && !typedCmd.dataset.typed) {
    typedCmd.dataset.typed = '1';
    const fullText = typedCmd.dataset.typeCmd || typedCmd.textContent;
    typedCmd.textContent = '';
    let i = 0;
    function typeNext() {
      i += 1;
      typedCmd.textContent = fullText.slice(0, i);
      if (i < fullText.length) {
        window.setTimeout(typeNext, 22);
      }
    }
    window.setTimeout(typeNext, 140);
  }
}

function syncRibbonTrack(track, minWidth) {
  if (!track) return 0;
  const firstGroup = track.querySelector('.kr-group');
  if (!firstGroup) return 0;
  const loopWidth = firstGroup.getBoundingClientRect().width;
  if (!(loopWidth > 0)) return 0;

  const containerWidth = Math.max(
    minWidth || 0,
    track.parentElement ? track.parentElement.clientWidth : 0
  );
  const needed = Math.max(2, Math.ceil(containerWidth / loopWidth) + 2);
  while (track.children.length < needed) {
    track.appendChild(firstGroup.cloneNode(true));
  }
  return loopWidth;
}

// Pure-math cached scroll loop — ZERO getBoundingClientRect() during scroll
function initScrollChoreography() {
  const heroCopy = document.querySelector('.hero-copy');
  const heroWin = document.querySelector('.mte-window');
  const krTop = document.getElementById('kr-top');
  const krBot = document.getElementById('kr-bot');
  const dlPanel = document.querySelector('.dl-panel');

  const navLinks = Array.from(document.querySelectorAll('.nav-links a[href^="#"]'));
  const getScrollY = () => window.scrollY || 0;
  const getViewH = () => Math.max(window.innerHeight, 1);
  const getDocH = () => document.documentElement.scrollHeight;

  let cache = {};
  let smoothY = getScrollY();
  let targetY = smoothY;
  let rafId = 0;

  function measure(el) {
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { top: r.top + getScrollY(), height: r.height };
  }

  function rebuildCache() {
    const vh = getViewH();
    const vw = window.innerWidth;
    const maxScroll = Math.max(1, getDocH() - vh);
    cache = {
      vh,
      vw,
      maxScroll,
      heroWin: measure(heroWin),
      krTopLoop: syncRibbonTrack(krTop, vw),
      krBotLoop: syncRibbonTrack(krBot, vw),
      dl: measure(dlPanel),
      navSections: navLinks
        .map((link) => {
          const el = document.querySelector(link.getAttribute('href'));
          return el ? { link, box: measure(el) } : null;
        })
        .filter(Boolean),
    };
  }

  function clamp01(v) {
    return Math.min(1, Math.max(0, v));
  }

  function updateFrame() {
    smoothY += (targetY - smoothY) * 0.18;
    const { vh, maxScroll } = cache;

    // 1. Hero copy subtle lift
    if (heroCopy && smoothY < vh * 1.1) {
      const p = clamp01(smoothY / (vh * 0.72));
      heroCopy.style.transform = `translate3d(0, ${(-p * 28).toFixed(1)}px, 0)`;
      heroCopy.style.opacity = (1 - p * 0.45).toFixed(3);
    }

    // 2. Hero MTE Workbench smooth 3D unfold
    if (heroWin && cache.heroWin && smoothY < cache.heroWin.top + cache.heroWin.height + 100) {
      const top = cache.heroWin.top - smoothY;
      const centerRatio = (top + cache.heroWin.height * 0.45) / vh;
      const tilt = Math.max(-2.5, Math.min(8.5, (centerRatio - 0.5) * 14));
      const scale = 1 - Math.abs(tilt) * 0.0055;
      heroWin.style.transform = `perspective(1400px) rotateX(${tilt.toFixed(2)}deg) scale(${scale.toFixed(4)})`;
    }

    // 3. Dual-track scroll-scrubbed kinetic ribbon
    if (krTop && cache.krTopLoop > 0) {
      const topLoop = cache.krTopLoop;
      const topOffset = (((smoothY * 0.3) % topLoop) + topLoop) % topLoop;
      krTop.style.transform = `translate3d(${(-topOffset).toFixed(2)}px, 0, 0)`;
    }
    if (krBot && cache.krBotLoop > 0) {
      const botLoop = cache.krBotLoop;
      const botOffset = (((smoothY * 0.24) % botLoop) + botLoop) % botLoop;
      krBot.style.transform = `translate3d(${(botOffset - botLoop).toFixed(2)}px, 0, 0)`;
    }

    // 4. Download CTA Panel unfold (skip transform when particle-scroll owns its entrance)
    if (
      dlPanel &&
      cache.dl &&
      !document.documentElement.classList.contains('has-particle-scroll') &&
      !document.documentElement.classList.contains('has-particle-fallback')
    ) {
      const top = cache.dl.top - smoothY;
      if (top < vh * 1.15 && top + cache.dl.height > 0) {
        const norm = smoothY >= maxScroll - 24 ? 1 : clamp01((vh - top) / (vh * 0.62));
        const sc = 0.93 + norm * 0.07;
        const ty = (1 - norm) * 24;
        dlPanel.style.transform = `translate3d(0, ${ty.toFixed(1)}px, 0) scale(${sc.toFixed(4)})`;
      }
    }

    // 5. Active nav link sync
    const anchorY = vh * 0.34;
    let activeLink = null;
    if (smoothY >= maxScroll - 24 && cache.navSections.length) {
      activeLink = cache.navSections[cache.navSections.length - 1].link;
    } else {
      for (const item of cache.navSections) {
        const top = item.box.top - smoothY;
        if (top <= anchorY && top + item.box.height > anchorY * 0.5) {
          activeLink = item.link;
        }
      }
    }
    navLinks.forEach((a) => a.classList.toggle('is-active', a === activeLink));

    if (Math.abs(targetY - smoothY) > 0.4) {
      rafId = requestAnimationFrame(updateFrame);
    } else {
      smoothY = targetY;
      rafId = 0;
    }
  }

  function kick() {
    targetY = getScrollY();
    if (!rafId) rafId = requestAnimationFrame(updateFrame);
  }

  rebuildCache();
  window.addEventListener('scroll', kick, { passive: true });
  let resizeTid = 0;
  window.addEventListener(
    'resize',
    () => {
      window.clearTimeout(resizeTid);
      resizeTid = window.setTimeout(() => {
        rebuildCache();
        kick();
      }, 160);
    },
    { passive: true }
  );
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(() => {
      rebuildCache();
      kick();
    });
  }
  kick();
}

// Lightweight pointer polish (no continuous RAF loop!)
function initPointerCraft() {
  const finePointer = window.matchMedia('(pointer: fine)').matches;
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  if (!finePointer || reduced) return;

  const glowCards = document.querySelectorAll(
    '.feat-visual, .theme-option, .code-card'
  );
  glowCards.forEach((card) => {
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
