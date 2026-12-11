// @ts-check
import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import { unified } from '@astrojs/markdown-remark';
import { codeThemes } from './src/styles/code-themes.mjs';
import { rehypeBase } from './src/plugins/rehype-base.mjs';

// El sitio se publica en GitHub Pages, bajo el nombre del repo. Con un dominio
// propio, `base` pasa a ser '/' y `site` el dominio.
const site = 'https://godoylucase.github.io';
const base = '/software-factory-poc';

export default defineConfig({
	site,
	base,
	markdown: { processor: unified({ rehypePlugins: [[rehypeBase, { base }]] }) },
	integrations: [
		starlight({
			title: 'factory',
			description: 'De un issue de GitHub a un pull request listo para revisar.',
			locales: { root: { label: 'Español', lang: 'es' } },
			logo: {
				light: './src/assets/sl-claro.svg',
				dark: './src/assets/sl-oscuro.svg',
				alt: 'Soy Lugo',
			},
			customCss: ['./src/styles/soy-lugo.css'],
			expressiveCode: {
				themes: codeThemes,
				useStarlightUiThemeColors: true,
				styleOverrides: { borderRadius: '9px' },
			},
			sidebar: [
				{
					label: 'Primeros pasos',
					items: ['empezar/como-funciona', 'empezar/instalar', 'empezar/primer-run'],
				},
				{
					label: 'Adaptar a tu proyecto',
					items: [
						'personalizar/panorama',
						'personalizar/factory-gate',
						'personalizar/arquitectura-y-estandares',
						'personalizar/escribir-issues',
						'personalizar/ajustar-config',
						'personalizar/ci-y-github',
					],
				},
				{
					label: 'Guías',
					items: ['guias/seguir-un-run', 'guias/run-frenado', 'guias/dividir-un-issue'],
				},
				{
					label: 'Referencia',
					items: ['referencia/comandos', 'referencia/configuracion'],
				},
			],
		}),
	],
});
