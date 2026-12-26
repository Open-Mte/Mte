import type { APIRoute } from 'astro';
import releaseData from '../../data/release.json';

export const GET: APIRoute = () =>
  new Response(`${JSON.stringify(releaseData, null, 2)}\n`, {
    headers: {
      'Content-Type': 'application/json; charset=utf-8',
    },
  });
