// Colores del código con la paleta de Soy Lugo: violeta (púrpura sobre fondo
// claro) para comandos, palabras clave y claves; verde para textos y valores.

/**
 * @param {{ name: string, type: 'dark' | 'light', background: string, text: string,
 *   accent: string, value: string, comment: string }} palette
 */
const codeTheme = ({ name, type, background, text, accent, value, comment }) => ({
	name,
	type,
	colors: { 'editor.background': background, 'editor.foreground': text },
	tokenColors: [
		{ scope: ['comment'], settings: { foreground: comment } },
		{
			scope: [
				'keyword',
				'storage',
				'entity.name.function',
				'entity.name.command',
				'entity.name.tag',
				'support.function',
				'support.type.property-name',
			],
			settings: { foreground: accent },
		},
		{ scope: ['string', 'constant'], settings: { foreground: value } },
	],
});

export const codeThemes = [
	codeTheme({
		name: 'soy-lugo-dark',
		type: 'dark',
		background: '#1b1b20',
		text: '#f5f5f7',
		accent: '#b4a1fa',
		value: '#c0f46b',
		comment: '#b7b7c0',
	}),
	codeTheme({
		name: 'soy-lugo-light',
		type: 'light',
		background: '#ffffff',
		text: '#101012',
		accent: '#6e51c6',
		value: '#28440d',
		comment: '#5a5862',
	}),
];
