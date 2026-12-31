# factory

> **Documentación:** [godoylucase.github.io/software-factory-poc/](https://godoylucase.github.io/software-factory-poc/). Es la guía para usar la factory en un proyecto, de la instalación al primer PR. Este README es la entrada al manual del **Driver**, y el detalle sigue por tema en la [Referencia](#referencia).

La software factory lleva un issue `ready-for-agent` hasta un PR listo para review. Un **Driver** determinista, escrito en Go, maneja el **Run** de punta a punta y solo invoca un modelo para lo que ningún código puede resolver: implementar, revisar y escribir el PR. Cada invocación es un **Atomic Agent**, con un **Role**, un **Brief** de entrada y un **Report** de salida que el **Driver** valida contra un schema. Lo que decide si un cambio sirve no es el modelo, sino el **Gate**: el target `factory-gate` del `Makefile` del proyecto.

Este directorio es la factory entera: se copia tal cual en `factory/` de cada repo que la usa, su cliente, y no lee nada de afuera ([ADR «Frontera de la factory»](docs/adr/0002-factory-boundary.md)). La versión instalada está en [`VERSION`](VERSION).

- [Cómo funciona](#cómo-funciona)
- [Empezar](#empezar)
- [Comandos](#comandos)
- [Cuando un Run frena](#cuando-un-run-frena)
- [Qué hay en este directorio](#qué-hay-en-este-directorio)
- [Referencia](#referencia)

## Cómo funciona

```
issue ready-for-agent
        │
        ▼
   Preflight ─────────── contrato del cliente y Gate en verde sobre la base
        │
        ├── Direct Run ── Implementer ─► Gate ─► commit en factory/issue-<n> ─► PR en draft
        │
        └── Breakdown ─── publica los tickets como sub-issues
                          └─► Implementers en paralelo ─► Gate ─► integración de a uno ─► PR en draft
        │
        ▼
   Review ──── Reviewer ─► Findings en el PR ─► una ronda de correcciones del Implementer ─► Gate
        │
        ▼
   PR ──────── PR Writer ─► Gate final ─► PR listo para review
```

1. **[Preflight](docs/referencia/preflight.md#preflight).** Antes de crear ramas o invocar un modelo, el **Driver** comprueba el entorno, el issue (la etiqueta `ready-for-agent` y una sección *Testing Decisions*) y, sobre la base del **Run**, el [Contrato del cliente](docs/referencia/contrato-del-cliente.md#contrato-del-cliente) y el **Gate** en verde. Si algo falla, frena sin tocar nada.
2. **Implementación.** Un issue sin **Breakdown** corre como **Direct Run**: su único ticket es el propio issue. Un issue con **Breakdown** (escrito por `/to-tickets` en `.factory/issue-<n>/tickets.json`) se publica como sub-issues, que se implementan en paralelo y se integran de a uno en la rama del **Run**. Ver [Stage de implementación de un Direct Run](docs/referencia/implementacion.md#stage-de-implementación-de-un-direct-run) y [Breakdown](docs/referencia/implementacion.md#breakdown).
3. **[Review](docs/referencia/review.md#stage-de-review).** El **Reviewer** revisa el diff contra los estándares del proyecto y contra el issue. El **Driver** publica sus **Findings** en el PR y el **Implementer** los corrige en una sola ronda, diciendo qué hizo con cada uno.
4. **[PR](docs/referencia/pr.md#stage-de-pr).** El **PR Writer** escribe el título y el cuerpo, el **Driver** suma la sección con las **Autonomous Decisions**, corre el **Gate** final y, en verde, marca el PR listo para review. El merge lo hace una persona.

Lo que el **Implementer** decide solo y lo que pregunta lo fija la [**Autonomy Policy**](docs/referencia/implementacion.md#la-autonomy-policy) del cliente, su `AUTONOMY.md`. Cada pregunta trae su recomendación, y cada decisión que toma sin preguntar queda registrada como **Autonomous Decision** en los commits del **Driver**, de donde la copian el review, el PR y el **Run Summary**.

Después de cada **Attempt** de un **Atomic Agent** corre el **Gate**. Un **Attempt** que falla (**Gate** en rojo, **Report** fuera de schema, timeout, efecto lateral prohibido) se repite hasta agotar los **Attempts** del **Stage**; agotados, el **Run** frena con la causa y qué hacer. El **Driver** no guarda estado propio: lo recalcula desde GitHub y desde sus commits en la rama del **Run**, así que volver a correr el mismo comando es un [**Resume**](docs/referencia/resume.md#resume) que retoma donde quedó. Lo que pasó en cada **Attempt** queda para auditar en [`.factory/`](docs/referencia/auditoria.md#factory), y el [**Dashboard**](docs/referencia/dashboard.md#dashboard) lo muestra mientras corre.

El diseño está en el [ADR «Factory v2»](docs/adr/0001-deterministic-driver-and-atomic-agents.md) y el vocabulario, en [`GLOSSARY.md`](GLOSSARY.md).

## Empezar

> **Usá la factory solo con issues escritos por gente de confianza.** Un **Run** ejecuta, sin sandbox y con los permisos de quien lo lanza, el código que los **Atomic Agents** escriben a partir del issue, y publica su rama antes de que una persona mire el diff.

Hace falta, en la máquina de quien corre el **Run**:

- Go, en la versión que pide [`go.mod`](go.mod), aunque el proyecto use otro lenguaje: el **Driver** corre desde el código fuente.
- [`gh`](https://cli.github.com/) autenticado contra el repo.
- [`claude`](https://docs.claude.com/en/docs/claude-code) con el plugin `mattpocock-skills` activo.
- Una identidad de git (`user.name` y `user.email`).

Lo que el **Driver** necesita del repo, de GitHub y de esa máquina está en el [Contrato del cliente](docs/referencia/contrato-del-cliente.md). Para sumar la factory a un repo:

1. **Copiarla.** Desde el repo que tiene la versión que querés llevar, `make -C factory deploy TO=<ruta absoluta del cliente>` instala o actualiza `factory/` en el cliente, sin commitear ([Instalar y actualizar](docs/referencia/instalar.md#instalar-y-actualizar)).
2. **Crear los archivos del cliente.** En la raíz del cliente, `make -f factory/factory.mk factory-init` crea desde [`templates/`](templates/) lo que falta: `Makefile`, `factory.json`, `AGENTS.md`, `AUTONOMY.md` (la **Autonomy Policy**, lista para usar), `CODING_STANDARDS.md`, `GLOSSARY.md`, `CLAUDE.md`, `.gitignore` y un formulario de issue ([Crear los archivos del cliente](docs/referencia/instalar.md#crear-los-archivos-del-cliente)).
3. **Completarlos.** Cada `TODO(factory):`, sobre todo qué corre `factory-gate` en el `Makefile` y el repo de GitHub en `factory.json` ([Config](docs/referencia/contrato-del-cliente.md#config)), más las líneas que `factory-init` pidió pegar en archivos que ya existían.
4. **Comprobar el contrato.** `make factory-doctor` lista cada falla con su arreglo, hasta terminar con `factory-doctor: OK` ([Comprobar el contrato](docs/referencia/instalar.md#comprobar-el-contrato)).
5. **Commitear en la rama base** y correr el primer **Run** sobre un issue con `ready-for-agent` y una sección *Testing Decisions*:

   ```bash
   make factory ISSUE=<n>
   ```

El exit code es 0 solo cuando el PR queda listo para review. Para actualizar la factory después, se repiten los pasos 1 y 4.

## Comandos

Todos se corren desde la raíz del cliente y vienen de [`factory.mk`](factory.mk), que su `Makefile` incluye.

| Comando | Qué hace |
| --- | --- |
| `make factory ISSUE=<n>` | Corre un **Run** sobre el issue `<n>`, o lo retoma si ya empezó ([Uso](docs/referencia/uso.md#uso)). |
| `make factory-dashboard` | Abre el **Dashboard**, una página local que sigue los **Runs** de todos los worktrees. Solo lee ([Dashboard](docs/referencia/dashboard.md#dashboard)). |
| `make factory-stats [SINCE=<AAAA-MM-DD>]` | Cuántos **Runs** terminaron sin **Interventions**, cuántos tokens cuesta cada PR mergeado y cuántas **Autonomous Decisions** tomó cada **Run** ([Estadísticas](docs/referencia/estadisticas.md#estadísticas)). |
| `make factory-doctor` | Comprueba el contrato del cliente y lista cada falla con su arreglo ([Comprobar el contrato](docs/referencia/instalar.md#comprobar-el-contrato)). |
| `make factory-init` | Crea los archivos del cliente que faltan, sin tocar los existentes ([Crear los archivos del cliente](docs/referencia/instalar.md#crear-los-archivos-del-cliente)). |

Para cambiar la factory en sí, los targets de calidad (`make check`, `make fmt`, `make test-integration`) están en el [`Makefile`](Makefile) de este directorio, y las convenciones, en [`AGENTS.md`](AGENTS.md).

## Cuando un Run frena

El mensaje dice la causa, el **Stage**, el **Attempt** y qué hacer, y queda también en `.factory/issue-<n>/driver.log`. Los casos más comunes:

- **Pregunta abierta** (`needs-info`): el **Implementer** dejó la pregunta en el issue o en el sub-issue, con su recomendación y por qué pregunta. Contestala (un «sí» acepta la recomendación) con un comentario ahí mismo, volvé a poner `ready-for-agent` y corré `make factory ISSUE=<n>` otra vez ([qué comentarios leen los agentes](docs/referencia/resume.md#preguntas-y-respuestas)).
- **El contrato del cliente no se cumple**: `make factory-doctor`, arreglar, llevar el arreglo a la base y volver a correr.
- **Gate agotado u otra causa**: revisar el worktree y la auditoría en `.factory/issue-<n>/`, destrabar y volver a correr. Lo ya hecho no se repite.

La lista completa está en [Resume](docs/referencia/resume.md#resume).

## Qué hay en este directorio

| Ruta | Qué es |
| --- | --- |
| [`cmd/`](cmd/) | Los programas: `factory` (el **Driver**), `doctor`, `dashboard` y `stats`. |
| [`driver/`](driver/) | El **Driver**: preflight, **Stages**, **Gate**, **Resume**, **Run Summary** y el schema de `tickets.json`. |
| [`roles/`](roles/) | Prompt, plantilla del **Brief** y schema del **Report** de cada **Role**: `implementer`, `reviewer` y `pr_writer`. Van embebidos en el binario. |
| [`claudecli/`](claudecli/), [`ghcli/`](ghcli/) | Los adapters del runtime `claude` y de GitHub (`gh`). |
| [`dashboard/`](dashboard/), [`stats/`](stats/) | El **Dashboard** y las estadísticas. |
| [`workspace/`](workspace/workspace.go) | El layout de `.factory/`, ramas y worktrees, compartido por el **Driver** y el **Dashboard**. |
| [`templates/`](templates/), [`scripts/`](scripts/) | Lo que copia `factory-init` y los scripts de `deploy` e `init`. |
| [`factory.mk`](factory.mk) | Los targets que el `Makefile` del cliente incluye. |
| [`docs/`](docs/) | La [Referencia](docs/referencia/), los ADRs y la [regla de `/to-tickets`](docs/to-tickets.md). |
| [`GLOSSARY.md`](GLOSSARY.md), [`AGENTS.md`](AGENTS.md), [`CODING_STANDARDS.md`](CODING_STANDARDS.md) | El vocabulario, las convenciones para cambiar la factory y su guía de estilo. |

---

# Referencia

El detalle de cada parte, en el orden en que la recorre un **Run**: cómo se instala y se configura, qué hace cada **Stage**, cómo se retoma y qué deja para auditar. Va un archivo por tema en [`docs/referencia/`](docs/referencia/): se lee el que toca, no todos.

| Tema | Qué cubre |
| --- | --- |
| [Uso](docs/referencia/uso.md) | `make factory ISSUE=<n>`, el guard de un **Run** dentro de otro y el log del **Driver**. |
| [Instalar y actualizar](docs/referencia/instalar.md) | `deploy`, `factory-init`, `factory-doctor` y la versión de la factory. |
| [Contrato del cliente](docs/referencia/contrato-del-cliente.md) | Lo que el **Driver** necesita del cliente y los campos de `factory.json`. |
| [`FACTORY_RUNTIME`](docs/referencia/runtime.md) | El runtime `claude`: cómo se invoca, su aislamiento, sus tokens, sus **Failures** `runtime` y cómo seguir un **Attempt** en vivo. |
| [Preflight](docs/referencia/preflight.md) | Qué comprueba el **Driver** antes de crear ramas o invocar un modelo. |
| [Implementación](docs/referencia/implementacion.md) | El **Direct Run**, el **Breakdown**, su publicación, la frontera, la concurrencia, la integración y el cuerpo del PR de un **Run** con **Breakdown**. |
| [Review](docs/referencia/review.md) | El **Stage** de review y los **Findings** del **Reviewer** en el PR. |
| [PR](docs/referencia/pr.md) | El **Stage** de PR y el **Gate** final. |
| [Resume](docs/referencia/resume.md) | Cómo se retoma un **Run** según dónde frenó, y las preguntas y respuestas. |
| [Auditoría](docs/referencia/auditoria.md) | El **Run Summary** y lo que queda en `.factory/`. |
| [Dashboard](docs/referencia/dashboard.md) | La página local que sigue los **Runs**. |
| [Detalle de un Run en el Dashboard](docs/referencia/dashboard-detalle.md) | Lo que muestra de cada **Run**: tickets, línea de tiempo y transcript. |
| [Estadísticas](docs/referencia/estadisticas.md) | `make factory-stats`: **Runs** sin **Interventions**, tokens por PR y **Autonomous Decisions** por **Run**. |
