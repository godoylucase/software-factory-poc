// @ts-check
import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import { codeThemes } from './src/styles/code-themes.mjs';

export default defineConfig({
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
