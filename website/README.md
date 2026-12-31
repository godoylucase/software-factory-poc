# Sitio de documentación de la factory

> **En progreso.** Es una prueba de concepto: está [publicada](https://godoylucase.github.io/software-factory-poc/) con un aviso de borrador, y sus pasos no se probaron en un repo real. Qué falta y cómo retomarla está en [PROXIMOS-PASOS.md](PROXIMOS-PASOS.md).

Documentación para quien usa la factory, hecha con [Starlight](https://starlight.astro.build/). Las páginas están en `src/content/docs/`.

Los colores, las fuentes y el logo son los de la marca Soy Lugo, copiados a `src/styles/` y `src/assets/`.

```bash
npm install
```

```bash
npm run dev
```

`npm run build` genera el sitio estático en `dist/`. En desarrollo se ve bajo `http://localhost:4321/software-factory-poc/`, porque así se publica.

Al mergear a `main` un cambio que toque `website/`, el workflow `docs` lo publica en GitHub Pages. En cada PR solo comprueba que compile.
