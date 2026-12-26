import { existsSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { releaseDisplay } from './release';

export interface ChangelogGroup {
  category: string;
  items: string[];
}

export interface ChangelogRelease {
  version: string;
  date: string;
  releaseUrl: string;
  groups: ChangelogGroup[];
  totalItems: number;
}

const DATE_RE = /\b\d{4}-\d{2}-\d{2}\b/;

function stripHeadingVersion(token: string): string {
  const clean = token.startsWith('[') ? token.slice(1).split(']')[0] : token;
  return clean.replace(/^v/i, '');
}

function parseChangelogMarkdown(src: string, repo: string): ChangelogRelease[] {
  const lines = src.replace(/\r\n/g, '\n').split('\n');
  const releases: ChangelogRelease[] = [];

  let current: ChangelogRelease | null = null;
  let currentGroup: ChangelogGroup | null = null;
  let fenceMark = '';
  let fenceWidth = 0;

  const ensureGroup = (category: string): ChangelogGroup => {
    if (!current) {
      throw new Error('No active release section');
    }
    const existing = current.groups.find((g) => g.category === category);
    if (existing) return existing;
    const created: ChangelogGroup = { category, items: [] };
    current.groups.push(created);
    return created;
  };

  for (const rawLine of lines) {
    const trimmedLeft = rawLine.replace(/^ +/, '');
    const indent = rawLine.length - trimmedLeft.length;
    if (indent <= 3 && (trimmedLeft.startsWith('```') || trimmedLeft.startsWith('~~~'))) {
      const mark = trimmedLeft[0];
      let width = 0;
      while (width < trimmedLeft.length && trimmedLeft[width] === mark) width++;
      const tail = trimmedLeft.slice(width);
      if (fenceWidth > 0) {
        if (mark === fenceMark && width >= fenceWidth && tail.trim() === '') {
          fenceWidth = 0;
          fenceMark = '';
        }
        continue;
      }
      if (mark !== '`' || !tail.includes('`')) {
        fenceMark = mark;
        fenceWidth = width;
        continue;
      }
    }
    if (fenceWidth > 0) continue;

    if (rawLine.startsWith('## ')) {
      const rest = rawLine.slice(3).trim();
      const firstToken = rest.split(/\s+/)[0] || '';
      const version = stripHeadingVersion(firstToken);
      const dateMatch = rest.match(DATE_RE);
      if (version) {
        current = {
          version,
          date: dateMatch ? dateMatch[0] : '',
          releaseUrl: `https://github.com/${repo}/releases/tag/v${version}`,
          groups: [],
          totalItems: 0,
        };
        releases.push(current);
        currentGroup = null;
      }
      continue;
    }

    if (!current) continue;

    const trimmedRight = rawLine.replace(/[ \t]+$/, '');
    if (trimmedRight.startsWith('### ')) {
      currentGroup = ensureGroup(trimmedRight.slice(4).trim());
      continue;
    }

    if (trimmedRight.startsWith('- ') || trimmedRight.startsWith('* ')) {
      const text = trimmedRight.slice(2).trim();
      if (text) {
        const group = currentGroup ?? ensureGroup('');
        group.items.push(text);
        current.totalItems++;
      }
      continue;
    }

    if ((trimmedRight.startsWith('  ') || trimmedRight.startsWith('\t')) && currentGroup && currentGroup.items.length > 0) {
      const cont = trimmedRight.trim();
      if (cont) {
        currentGroup.items[currentGroup.items.length - 1] += ` ${cont}`;
      }
    }
  }

  return releases.filter((r) => r.totalItems > 0);
}

function buildFallbackRelease(repo: string): ChangelogRelease[] {
  const groups: ChangelogGroup[] = [];
  for (const item of releaseDisplay.items) {
    const cat = item.category || '';
    let group = groups.find((g) => g.category === cat);
    if (!group) {
      group = { category: cat, items: [] };
      groups.push(group);
    }
    group.items.push(item.text);
  }
  return [
    {
      version: releaseDisplay.version,
      date: releaseDisplay.date,
      releaseUrl: `https://github.com/${repo}/releases/tag/v${releaseDisplay.version}`,
      groups,
      totalItems: releaseDisplay.items.length,
    },
  ];
}

export function getAllChangelogReleases(): ChangelogRelease[] {
  const repo = releaseDisplay.repo || 'Open-Mte/Mte';
  const candidates = [
    path.resolve(process.cwd(), '../CHANGELOG.md'),
    path.resolve(process.cwd(), 'CHANGELOG.md'),
    fileURLToPath(new URL('../../../CHANGELOG.md', import.meta.url)),
  ];
  for (const changelogPath of candidates) {
    if (existsSync(changelogPath)) {
      const raw = readFileSync(changelogPath, 'utf8');
      const parsed = parseChangelogMarkdown(raw, repo);
      if (parsed.length > 0) return parsed;
    }
  }
  return buildFallbackRelease(repo);
}

export function getCategoryMeta(category: string, lang: 'zh-CN' | 'en'): { label: string; tone: string } {
  const clean = category.trim();
  if (clean === '新增' || clean.toLowerCase() === 'added') {
    return { label: lang === 'en' ? 'Added' : '新增', tone: 'added' };
  }
  if (clean === '变更' || clean.toLowerCase() === 'changed') {
    return { label: lang === 'en' ? 'Changed' : '变更', tone: 'changed' };
  }
  if (clean === '修复' || clean.toLowerCase() === 'fixed') {
    return { label: lang === 'en' ? 'Fixed' : '修复', tone: 'fixed' };
  }
  return { label: clean || (lang === 'en' ? 'Update' : '更新'), tone: 'default' };
}
