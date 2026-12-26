import rawRelease from '../data/release.json';

export interface ChangelogItem {
  category?: string;
  text: string;
}

export interface ReleaseData {
  version: string;
  date: string;
  goVersion: string;
  mygoVersion: string;
  repo: string;
  changelogUrl: string;
  releaseUrl: string;
  totalItems: number;
  items: ChangelogItem[];
}

export interface InlineCodeSegment {
  code: boolean;
  text: string;
}

export const releaseData: ReleaseData = rawRelease;

export const releaseDisplay = {
  ...releaseData,
  mygoShort: releaseData.mygoVersion.replace(/^v[\d.]+-/, ''),
  goMinor: releaseData.goVersion.split('.').slice(0, 2).join('.'),
};

export function splitInlineCode(text: string): InlineCodeSegment[] {
  return String(text)
    .split(/`([^`]+)`/g)
    .map((part, index) => ({
      code: index % 2 === 1,
      text: part,
    }))
    .filter((segment) => segment.text.length > 0);
}
