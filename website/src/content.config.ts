import { defineCollection } from 'astro:content';
import { glob } from 'astro/loaders';
import { z } from 'astro/zod';

/**
 * Content collections prepared for upcoming documentation and blog sections.
 * Add `.md` / `.mdx` entries under `src/content/docs/` or `src/content/blog/`
 * and wire route pages under `src/pages/docs/` and `src/pages/blog/`.
 */
const docs = defineCollection({
  loader: glob({ pattern: '**/*.{md,mdx}', base: './src/content/docs' }),
  schema: z.object({
    title: z.string(),
    description: z.string().optional(),
    lang: z.enum(['zh-CN', 'en']).default('zh-CN'),
    section: z.string().optional(),
    order: z.number().default(0),
    draft: z.boolean().default(false),
    updatedAt: z.coerce.date().optional(),
  }),
});

const blog = defineCollection({
  loader: glob({ pattern: '**/*.{md,mdx}', base: './src/content/blog' }),
  schema: z.object({
    title: z.string(),
    description: z.string().optional(),
    lang: z.enum(['zh-CN', 'en']).default('zh-CN'),
    publishedAt: z.coerce.date(),
    updatedAt: z.coerce.date().optional(),
    author: z.string().default('Open-Mte'),
    tags: z.array(z.string()).default([]),
    draft: z.boolean().default(false),
  }),
});

export const collections = { docs, blog };
