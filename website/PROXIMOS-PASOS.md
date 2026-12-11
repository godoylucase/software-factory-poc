# Próximos pasos del sitio de documentación

El sitio es una prueba de concepto: muestra cómo quedaría la documentación de la factory para quien la usa, y no va a producción por ahora. Para publicarlo faltan algunas cosas, que están abajo en el orden en que conviene resolverlas.

## Qué hay

- Quince páginas en `src/content/docs/`: la portada, primeros pasos, la sección «Adaptar a tu proyecto» (el `Gate`, la arquitectura y los estándares, los issues, la config y el CI), guías y referencia.
- [Starlight](https://starlight.astro.build/) con la marca Soy Lugo, en modo oscuro y claro, con buscador.
- Los pasos de instalación y de uso salen de `factory/README.md` y **no se probaron en un repo real**.
- La sección «Adaptar a tu proyecto» sale de los prompts de los **Roles**, de `claudecli` y de la validación de la config. Se comprobó en un repo vacío que `make factory-doctor` acepta un `factory-gate` con varios prerrequisitos y rechaza un `context_pointers` que apunta a una carpeta, y que el target de formato de Go falla con un archivo sin formatear. Los comandos de las pestañas de Node y Python, y el de `depcruise`, son de la forma y **no se corrieron**.

## Cómo levantarlo

Hace falta Node 22.23.4 o posterior. Desde la raíz del repo:

```bash
npm install --prefix website
```

```bash
npm run dev --prefix website
```

El buscador solo funciona sobre el sitio compilado:

```bash
npm run build --prefix website -- --force
```

```bash
npm run preview --prefix website
```

El `--force` importa después de tocar `astro.config.mjs` o los colores del código, porque la caché puede dejar páginas con los bloques de código sin estilo.

## Qué falta

1. **Decidir cómo consigue la factory alguien de afuera.** La guía de instalación empieza copiándola desde «el repo que tiene la factory», y ese repo es privado y no tiene licencia. Mientras siga así, un sitio público describe algo que el lector no puede instalar. Las salidas son darle a la factory un repo propio o dejar el sitio para uso interno.
2. **Probar las guías en un repo vacío**, siguiéndolas al pie de la letra: instalar, correr `make factory-doctor` y completar un `Run` con un issue chico.
3. **Revisar los textos.** No pasaron por una revisión de estilo aparte (el skill `reviewing-technical-prose`).
4. **Completar el contenido.** Faltan el formato de `tickets.json`, cómo leer la salida de `make factory-stats` y capturas del `Dashboard`.
5. **Evitar que se desactualice.** Varios datos están dos veces, en `factory/README.md` y en el sitio. Hay que elegir cuál manda y sumar a CI que el sitio compile.
6. **Publicar.** La opción elegida es Cloudflare en el plan gratuito, con `website` como directorio, `npm run build` como comando y `dist` como salida. Falta completar `site` en `astro.config.mjs` para que se genere el sitemap. El sitio quedaría a la vista de cualquiera aunque el repo siga privado.

## Decisiones tomadas

- **Starlight**, porque es open source, es lo que usa [la documentación de Warp](https://docs.warp.dev/) (una de las referencias de partida) y ya trae buscador e interfaz en español. Docusaurus convendría solo si hiciera falta publicar varias versiones a la vez.
- **El sitio vive en `website/` y no en `factory/`**, porque `make -C factory deploy` copia `factory/` entera a cada repo cliente.
- **Cloudflare y no GitHub Pages**, porque en el plan gratuito de GitHub, Pages solo publica repos públicos.
- **La marca está copiada a mano**: la paleta en `src/styles/` y las fuentes y logos en `src/assets/`, tomados del repo de la marca. Si la marca cambia, hay que volver a copiarlos.
- **El lima marca la acción principal y el violeta los links y lo elegido.** En modo claro el botón principal va en negro, porque el lima casi no se distingue sobre fondo claro.

## Cómo se escribió el contenido

No hubo un prompt aparte: las páginas se escribieron en una conversación con Claude Code, con el pedido de orientarlas al usuario final. El procedimiento fue leer `factory/README.md`, el glosario, `factory.mk`, las plantillas y la validación de la config; ordenar las páginas por lo que el lector quiere hacer; y reescribir desde cero, dejando afuera el detalle interno.

Este prompt resume ese procedimiento, para la próxima iteración:

```text
Escribí la documentación de la factory en español, tratando de vos,
para quien la usa y no para quien la modifica.

Fuentes: factory/README.md, factory/GLOSSARY.md, factory/factory.mk y
factory/templates/. No afirmes nada que no puedas verificar ahí o en el código.

Estructura:
- Portada
- Primeros pasos: cómo funciona, instalar, primer Run
- Guías: seguir un Run, qué hacer si frena, dividir un issue grande
- Referencia: comandos y configuración

En cada página planteá primero el problema y después cómo se resuelve.
Dejá afuera el detalle interno. Los términos de la factory van en backticks.

Salida: páginas Markdown para Starlight en website/src/content/docs/.
```
