import { DEFAULT_LOCALE, I18N, type Locale, type TranslationKey } from './ui';
import { releaseDisplay } from '../utils/release';
import { withBase } from '../utils/url';

export function normalizeLocale(raw?: string | null): Locale {
  if (!raw) return DEFAULT_LOCALE;
  const lower = raw.toLowerCase();
  if (lower === 'en' || lower.startsWith('en-')) return 'en';
  return 'zh-CN';
}

export function getAlternateLocale(lang: Locale): Locale {
  return lang === 'zh-CN' ? 'en' : 'zh-CN';
}

export function formatCopy(
  text: string,
  vars: { version?: string; date?: string; goVersion?: string; mygoVersion?: string } = releaseDisplay
): string {
  return text
    .replaceAll('{version}', vars.version ?? releaseDisplay.version)
    .replaceAll('{date}', vars.date ?? releaseDisplay.date)
    .replaceAll('{goVersion}', vars.goVersion ?? releaseDisplay.goVersion)
    .replaceAll('{mygoVersion}', vars.mygoVersion ?? releaseDisplay.mygoVersion);
}

export function useTranslations(lang: Locale) {
  const dict = I18N[lang] ?? I18N[DEFAULT_LOCALE];
  return (key: TranslationKey): string => formatCopy(dict[key]);
}

/**
 * Build a localized path respecting Astro's configured base path.
 * - zh-CN (default, unprefixed): `/Mte/` or `/Mte/<subpath>`
 * - en: `/Mte/en/` or `/Mte/en/<subpath>`
 */
export function getLocalePath(lang: Locale, subpath = ''): string {
  const clean = subpath.replace(/^\/+/, '');
  if (lang === DEFAULT_LOCALE) {
    return withBase(clean);
  }
  return withBase(clean ? `${lang}/${clean}` : `${lang}/`);
}

/**
 * Strip the configured base path and optional locale prefix from a pathname,
 * returning the locale-neutral relative subpath (e.g. `""`, `"docs/getting-started/"`).
 */
export function stripLocaleFromPath(pathname: string): string {
  const rawBase = import.meta.env.BASE_URL || '/';
  const baseNoTrail = rawBase.replace(/\/+$/, '');
  let rel = pathname;
  if (baseNoTrail && rel.startsWith(baseNoTrail)) {
    rel = rel.slice(baseNoTrail.length);
  }
  rel = rel.replace(/^\/+/, '');
  if (rel === 'en' || rel.startsWith('en/')) {
    rel = rel.slice(2).replace(/^\/+/, '');
  }
  return rel;
}

export function getLocaleOgImage(lang: Locale, site?: URL): string {
  const assetPath =
    lang === 'en' ? withBase('assets/screenshots/mte-en.png') : withBase('assets/screenshots/mte-zh-CN.png');
  return site ? new URL(assetPath, site).toString() : `https://open-mte.github.io${assetPath}`;
}
