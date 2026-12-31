# Software factory

Guía de este repo como cliente de la factory: cómo llevar acá un issue `ready-for-agent` a un PR con el **Driver**, que en este repo cambia la propia factory. La factory vive en `factory/` y funciona sola ([ADR «Frontera de la factory»](../../factory/docs/adr/0002-factory-boundary.md)); el detalle de cada **Stage**, de la config y de lo que el **Driver** da por hecho está en la referencia de [`factory/docs/referencia/`](../../factory/docs/referencia/), un archivo por tema, con su índice en [`factory/README.md`](../../factory/README.md#referencia). El diseño está en el ADR [«Factory v2»](../../factory/docs/adr/0001-deterministic-driver-and-atomic-agents.md) y el vocabulario en [`factory/GLOSSARY.md`](../../factory/GLOSSARY.md). Para cambiar la factory, empezá por [`factory/AGENTS.md`](../../factory/AGENTS.md).

## Instalar la factory en un cliente

Este repo es el de origen de la factory y también su primer cliente: solo `factory/` viaja a los clientes, y la raíz (este manual, `AGENTS.md`, el CI, `website/`) queda acá. Para sumar la factory a otro repo, o actualizarla ahí, el recorrido es el del [Contrato del cliente](../../factory/docs/referencia/contrato-del-cliente.md#contrato-del-cliente) ([ADR «Contrato del cliente»](../../factory/docs/adr/0003-client-contract.md)):

1. Desde este repo, `make deploy TO=<ruta absoluta del cliente>` (o `make -C factory deploy …`) copia `factory/` al cliente, sin commitear.
2. En el cliente, `make -f factory/factory.mk factory-init` crea los archivos que faltan a partir de `factory/templates/` y muestra las líneas que hay que pegar en los archivos que ya existían.
3. Completá cada `TODO(factory):` y pegá esas líneas.
4. `make factory-doctor` lista todo lo que falta, cada cosa con su arreglo, hasta terminar con `factory-doctor: OK`.
5. Con los archivos commiteados en la rama base, `make factory ISSUE=<n>` corre el primer **Run**.

Para actualizar un cliente, repetí los pasos 1 y 4. El cliente no edita su `factory/`: sus ajustes van en sus propios archivos.

## Cómo cumple este repo el contrato del cliente

El [Contrato del cliente](../../factory/docs/referencia/contrato-del-cliente.md#contrato-del-cliente) lista lo que el **Driver** necesita de un proyecto, y `make factory-doctor` comprueba cada requisito. Acá lo cumple así:

| Requisito | En este repo |
| --- | --- |
| `factory.mk` incluido | El `Makefile` de la raíz empieza con `include factory/factory.mk`, que trae `make factory`. |
| Config del **Driver** | [`factory.json`](../../factory.json) en la raíz. |
| Target `factory-gate` | En el `Makefile` de la raíz: `factory-gate: check test-integration`. Todo el código está en `factory/`, así que la raíz delega cada target en `factory/Makefile`. |
| Context pointers | `context_pointers` de `factory.json` lista `AGENTS.md`, `factory/CODING_STANDARDS.md` y `factory/GLOSSARY.md`. La guía de estilo y el glosario son los de la factory, sin copia en la raíz. `AGENTS.md` manda a `factory/AGENTS.md` a quien toque `factory/`. |
| `AUTONOMY.md` | En la raíz, con la **Autonomy Policy** de este repo: qué decide solo un **Atomic Agent** cuando un **Run** cambia la factory y qué pregunta. El `AGENTS.md` de la raíz la manda a seguir también en las sesiones interactivas. |
| `CLAUDE.md` | En la raíz, con `@AGENTS.md`. |
| `.factory/` ignorada | En el `.gitignore` de la raíz. |
| Ningún `TODO(factory):` pendiente | Los archivos que creó `factory-init` ya no tienen la marca. Esta guía la nombra citada como código, que no cuenta como pendiente. |
| Rama base, etiquetas y *Testing Decisions* | `main`, las etiquetas de triage de [`triage-labels.md`](triage-labels.md) y la sección *Testing Decisions* que escribe quien arma el spec. |
| Regla de `/to-tickets` | En [`factory/docs/to-tickets.md`](../../factory/docs/to-tickets.md), que enlaza el `AGENTS.md` de la raíz. |
| Formulario de issue | [`.github/ISSUE_TEMPLATE/factory.yml`](../../.github/ISSUE_TEMPLATE/factory.yml), que creó `factory-init`: arma un spec con la sección *Testing Decisions*. |
| `gh`, `claude`, `mattpocock-skills` e identidad de git | En la máquina del HumanEngineer que corre el **Run**. |

## Correr un Run

1. El issue tiene la etiqueta `ready-for-agent` y una sección *Testing Decisions*.
2. Opcional: `/to-tickets <n>` arma el **Breakdown** en `.factory/issue-<n>/tickets.json`. Sin él, el **Run** es un **Direct Run**.
3. Desde ese mismo checkout:

```bash
make factory ISSUE=<n>
```

Lo corre el HumanEngineer en su terminal, o un agente cuando se lo pide: en segundo plano, y avisa al terminar. El avance queda en `.factory/issue-<n>/driver.log`. El comando `/factory <n>` ([skill](../../.claude/skills/factory/SKILL.md)) hace ese recorrido.

## Cerrar un Run

El **Run** termina con el PR listo para review. Revisarlo y decidir el merge es del HumanEngineer. Con su OK, el agente llega hasta `main` sin más preguntas:

1. Si el PR tiene conflictos, mergea `origin/main` en `factory/issue-<n>`, los resuelve, corre las verificaciones de después de un merge (*Comandos de calidad* del [`AGENTS.md`](../../AGENTS.md)) y pushea.
2. Espera a que termine el CI.
3. Mergea con squash.

Si el CI falla o no corre, pregunta antes de mergear y dice por qué.

El comando `/merge-pr <pr>` ([skill](../../.claude/skills/merge-pr/SKILL.md)) hace ese recorrido, para este o cualquier otro PR; con `--force` reemplaza el CI por la verificación local.

## Runtime

`FACTORY_RUNTIME` elige el runtime de los **Atomic Agents**. Hoy solo existe `claude`, que es el valor por defecto. El modelo, el effort y el timeout de cada **Role** están en [`factory.json`](../../factory.json), la config del **Driver** para este proyecto, en la raíz del repo.

## Retomar un Run

Volver a correr el mismo comando es un **Resume**: el **Driver** recalcula el **Run** desde GitHub y git. Cuando frena, el mensaje dice la causa y qué hacer; el detalle de cada causa está en [Resume](../../factory/docs/referencia/resume.md#resume).

Si frenó por una pregunta (`needs-info`), contestala con un comentario en el issue o sub-issue donde quedó la pregunta, volvé a poner `ready-for-agent` y corré el comando.

El preflight comprueba el contrato del cliente sobre la base del **Run**, que en un **Resume** es su rama `factory/issue-<n>` (ver [Preflight](../../factory/docs/referencia/preflight.md#preflight)). Un **Run** abierto antes de ese cambio tiene una rama sin `factory-gate` ni los demás archivos del contrato, y su **Resume** frena: antes de retomarlo, llevá `main` a su rama (por ejemplo, mergeando `origin/main` en `factory/issue-<n>` y pusheando).

## `.factory/`

Carpeta local e ignorada por git, con el `tickets.json` del **Breakdown**, los worktrees del **Run** y los **Briefs**, **Reports**, transcripts y logs de cada **Attempt**. El **Driver** solo lee de ahí `tickets.json`. La estructura está en [`.factory/`](../../factory/docs/referencia/auditoria.md#factory).

Un **Run** frenado deja sus worktrees para auditar. Rescatá lo que quieras conservar antes de retomarlo: el **Resume** los recrea desde el remoto y descarta lo que haya, incluidos los commits sin pushear.

## Configuración del repositorio en GitHub

Estos ajustes no viven en el código: se cambian en GitHub. No son parte del contrato del cliente ni los comprueba `factory-doctor`, porque el **Driver** termina con el PR listo para review, antes del merge. Son una sugerencia: este repo los usa por su CI, y la [lista de sugerencias](../../factory/docs/referencia/contrato-del-cliente.md#contrato-del-cliente) del contrato recomienda los de merge a cualquier cliente.

| Ajuste | Valor | Por qué |
| --- | --- | --- |
| Estrategia de merge | Solo squash; merge commit y rebase desactivados | El título del PR queda como mensaje del commit en `main` y los commits intermedios de la factory (`Refs #<ticket>`) no tienen que cumplir Conventional Commits. |
| Mensaje del squash | Título = título del PR; cuerpo = cuerpo del PR | El título del PR ya está validado por CI; el cuerpo trae los `Closes #<n>` que cierran los issues. |
| Borrar rama al mergear | Activado | Las ramas de integración y de ticket no quedan colgadas en el remoto. |
| Protección de `main` | Ruleset «Proteger main»: solo PRs, con una aprobación que se descarta si entran commits nuevos; sin force push ni borrado; el rol admin puede saltear la aprobación, pero solo desde un PR | Cada PR necesita el OK del HumanEngineer. La excepción existe porque GitHub no deja aprobar un PR propio y los de la factory salen con su usuario: los mergea con `--admin`, como hace `/merge-pr`. No exige los checks: «CI es el gate» es una convención, y se mergea solo con CI en verde. |

Los de merge se aplicaron al crear el repo; la protección de `main`, el 2026-12-24, con el repo ya público. Si el repo se recrea o se mueve, hay que repetirlos.
