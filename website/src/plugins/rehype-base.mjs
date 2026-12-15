// Antepone `base` a los enlaces internos que empiezan con `/`.
//
// Astro no reescribe los enlaces de los .md y .mdx. Las páginas enlazan con
// rutas absolutas (`/empezar/instalar/`), que sirven en la raíz de un dominio
// pero no bajo un prefijo como el de GitHub Pages (`/software-factory-poc/`).
// Con este plugin las páginas siguen escribiéndose sin el prefijo.

/** @param {{ base?: string }} [options] */
export function rehypeBase({ base = '' } = {}) {
	const prefix = base.replace(/\/+$/, '');
	/** @param {any} node */
	const visit = (node) => {
		if (node.type === 'element' && node.tagName === 'a') {
			const href = node.properties?.href;
			if (
				prefix &&
				typeof href === 'string' &&
				href.startsWith('/') &&
				!href.startsWith('//') &&
				href !== prefix &&
				!href.startsWith(`${prefix}/`)
			) {
				node.properties.href = prefix + href;
			}
		}
		for (const child of node.children ?? []) visit(child);
	};
	return visit;
}
