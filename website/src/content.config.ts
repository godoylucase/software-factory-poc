import { defineCollection } from 'astro:content';
import { z } from 'astro/zod';
import { docsLoader } from '@astrojs/starlight/loaders';
import { docsSchema } from '@astrojs/starlight/schema';

export const collections = {
	docs: defineCollection({
		loader: docsLoader(),
		schema: docsSchema({
			// Aviso en todas las páginas mientras el sitio sea una prueba de concepto.
			extend: z.object({
				banner: z.object({ content: z.string() }).default({
					content: 'En progreso: esta documentación es un borrador y puede tener errores.',
				}),
			}),
		}),
	}),
};
