import { cpSync, existsSync, readFileSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'astro/config';
import mdx from '@astrojs/mdx';
import sitemap from '@astrojs/sitemap';

const site = process.env.ASTRO_SITE || 'https://mte.imalun.com';
const base = process.env.ASTRO_BASE || '/';
const normalizedBase = base.endsWith('/') ? base : `${base}/`;

const MIME_TYPES = {
  '.json': 'application/json; charset=utf-8',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.webp': 'image/webp',
  '.svg': 'image/svg+xml',
  '.ico': 'image/x-icon',
  '.gif': 'image/gif',
  '.txt': 'text/plain; charset=utf-8',
};

/**
 * Keep `website/assets/` at its original repository path (referenced by README
 * screenshots and benchmark scripts) while serving it at `<base>/assets/*` in
 * dev and copying it into `dist/assets/` during production builds.
 */
function websiteAssetsIntegration() {
  const assetsDir = fileURLToPath(new URL('./assets', import.meta.url));
  const mountPrefix = `${normalizedBase}assets/`;

  return {
    name: 'mte-website-assets',
    hooks: {
      'astro:server:setup': ({ server }) => {
        server.middlewares.use((req, res, next) => {
          const urlPath = (req.url || '').split('?')[0];
          if (!urlPath.startsWith(mountPrefix)) {
            return next();
          }

          let relPath;
          try {
            relPath = decodeURIComponent(urlPath.slice(mountPrefix.length));
          } catch {
            return next();
          }

          const resolved = path.resolve(assetsDir, relPath);
          if (!resolved.startsWith(`${assetsDir}${path.sep}`)) {
            res.statusCode = 403;
            res.end('Forbidden');
            return;
          }

          if (!existsSync(resolved) || !statSync(resolved).isFile()) {
            return next();
          }

          const ext = path.extname(resolved).toLowerCase();
          res.setHeader('Content-Type', MIME_TYPES[ext] || 'application/octet-stream');
          res.end(readFileSync(resolved));
        });
      },
      'astro:build:done': ({ dir }) => {
        if (!existsSync(assetsDir)) return;
        const outDir = fileURLToPath(dir);
        cpSync(assetsDir, path.join(outDir, 'assets'), { recursive: true });
      },
    },
  };
}

export default defineConfig({
  site,
  base,
  output: 'static',
  compressHTML: false,
  i18n: {
    defaultLocale: 'zh-CN',
    locales: ['zh-CN', 'en'],
    routing: {
      prefixDefaultLocale: false,
    },
  },
  integrations: [
    mdx(),
    sitemap({
      i18n: {
        defaultLocale: 'zh-CN',
        locales: {
          'zh-CN': 'zh-CN',
          en: 'en',
        },
      },
    }),
    websiteAssetsIntegration(),
  ],
  markdown: {
    shikiConfig: {
      themes: {
        light: 'github-light',
        dark: 'github-dark',
      },
    },
  },
});
