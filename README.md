# Software factory

La software factory lleva un issue `ready-for-agent` hasta un PR listo para review. Un **Driver** determinista, escrito en Go, maneja el **Run** y solo invoca un modelo (con `claude -p`) para lo que ningún código puede resolver: implementar, revisar y escribir el PR. Cada invocación es un **Atomic Agent** con un **Role**, un **Brief** de entrada y un **Report** de salida.

Este repo es el origen de la factory y también su primer cliente: la factory se construye a sí misma corriendo `make factory ISSUE=<n>` sobre sus propios issues ([ADR «La factory vive en su propio repo»](factory/docs/adr/0005-own-repo-and-self-hosting.md)).

## Qué hay en cada carpeta

| Ruta | Qué es |
| --- | --- |
| [`factory/`](factory/) | El producto: el **Driver**, los prompts de los **Roles**, los templates, el glosario y los ADRs. Es lo único que recibe un cliente con `make deploy`. Su manual es [`factory/README.md`](factory/README.md). |
| [`website/`](website/) | Sitio de documentación para quien usa la factory. Es una prueba de concepto, todavía no está publicado. |
| [`docs/agents/`](docs/agents/) | Configuración de este repo para los agentes: issue tracker, etiquetas de triage, dominio y manual operativo de los **Runs**. |
| [`.claude/skills/`](.claude/skills/) | Las skills `factory` (lanzar y seguir un **Run**) y `merge-pr`. |
| [`AGENTS.md`](AGENTS.md), [`factory.json`](factory.json), [`Makefile`](Makefile) | Este repo como cliente de la factory. No se distribuyen. |

Lo que vive en `factory/` llega a todos los clientes. Lo que vive en la raíz es de este repo.

## Comandos

El `Makefile` de la raíz delega en `factory/Makefile`. `make help` lista todos los targets.

```bash
make check
```

Es el gate de calidad: formato, lint, tests con `-race`, vulnerabilidades y que `go generate` no deje cambios.

```bash
make factory ISSUE=<n>
```

Corre un **Run** sobre el issue `<n>`. Lo lanza el HumanEngineer, desde un checkout de `main` al día.

```bash
make factory-dashboard
```

Abre el **Dashboard** local para seguir los **Runs**.

```bash
make deploy TO=<ruta absoluta del cliente>
```

Instala o actualiza la factory en un repo cliente: copia `factory/` y nada más.

## Para seguir leyendo

- [`factory/README.md`](factory/README.md): uso del **Driver**, contrato del cliente y configuración.
- [`factory/GLOSSARY.md`](factory/GLOSSARY.md): el vocabulario.
- [`factory/docs/adr/`](factory/docs/adr/): las decisiones de diseño.
- [`AGENTS.md`](AGENTS.md): convenciones de este repo, para personas y agentes.
- [`docs/agents/software-factory.md`](docs/agents/software-factory.md): cómo lanzar, seguir y mergear un **Run**.
