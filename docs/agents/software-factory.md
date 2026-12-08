# Software factory

Guía de este repo como cliente de la factory: cómo llevar acá un issue `ready-for-agent` a un PR con el **Driver**. La factory vive en `factory/` y funciona sola ([ADR «Frontera de la factory»](../../factory/docs/adr/0002-factory-boundary.md)); el detalle de cada **Stage**, de la config y de lo que el **Driver** da por hecho está en [`factory/README.md`](../../factory/README.md). El diseño está en el ADR [«Factory v2»](../../factory/docs/adr/0001-deterministic-driver-and-atomic-agents.md) y el vocabulario en [`factory/GLOSSARY.md`](../../factory/GLOSSARY.md). Para cambiar la factory, empezá por [`factory/AGENTS.md`](../../factory/AGENTS.md).

## Cómo cumple este repo el contrato del cliente

El [Contrato del cliente](../../factory/README.md#contrato-del-cliente) lista lo que el **Driver** necesita de un proyecto. Acá lo cumple así:

| Requisito | En este repo |
| --- | --- |
| Target `make factory` | En el `Makefile` de la raíz: corre `go run ./cmd/factory` dentro de `factory/` con `-repo` y `-config` apuntando a la raíz. |
| Config del **Driver** | [`factory.json`](../../factory.json) en la raíz. |
| Targets del **Gate** | `check` y `test-integration` (`gate.targets` de `factory.json`), que cubren el motor y delegan en `factory/`. |
| `AGENTS.md` y `CODING_STANDARDS.md` | En la raíz; `AGENTS.md` manda a `factory/AGENTS.md` a quien toque `factory/`. |
| `.factory/` ignorada | En el `.gitignore` de la raíz. |
| Rama base, etiquetas y *Testing Decisions* | `main`, las etiquetas de triage de [`triage-labels.md`](triage-labels.md) y la sección *Testing Decisions* que escribe quien arma el spec. |
| Regla de `/to-tickets` | En el `AGENTS.md` de la raíz. |
| `gh`, `claude` y `mattpocock-skills` | En la máquina del HumanEngineer que corre el **Run**. |

## Correr un Run

1. El issue tiene la etiqueta `ready-for-agent` y una sección *Testing Decisions*.
2. Opcional: `/to-tickets <n>` arma el **Breakdown** en `.factory/issue-<n>/tickets.json`. Sin él, el **Run** es un **Direct Run**.
3. Desde ese mismo checkout:

```bash
make factory ISSUE=<n>
```

El **Run** termina con el PR listo para review. Revisarlo y mergearlo es del HumanEngineer.

## Runtime

`FACTORY_RUNTIME` elige el runtime de los **Atomic Agents**. Hoy solo existe `claude`, que es el valor por defecto. El modelo, el effort y el timeout de cada **Role** están en [`factory.json`](../../factory.json), la config del **Driver** para este proyecto, en la raíz del repo.

## Retomar un Run

Volver a correr el mismo comando es un **Resume**: el **Driver** recalcula el **Run** desde GitHub y git. Cuando frena, el mensaje dice la causa y qué hacer; el detalle de cada causa está en [Resume](../../factory/README.md#resume).

Si frenó por una pregunta (`needs-info`), contestala en el issue o sub-issue donde quedó comentada, volvé a poner `ready-for-agent` y corré el comando.

## `.factory/`

Carpeta local e ignorada por git, con el `tickets.json` del **Breakdown**, los worktrees del **Run** y los **Briefs**, **Reports**, transcripts y logs de cada **Attempt**. El **Driver** solo lee de ahí `tickets.json`. La estructura está en [`.factory/`](../../factory/README.md#factory).

Un **Run** frenado deja sus worktrees para auditar. Rescatá lo que quieras conservar antes de retomarlo: el **Resume** los recrea desde el remoto y descarta lo que haya, incluidos los commits sin pushear.

## Configuración del repositorio en GitHub

Estos ajustes no viven en el código: se cambian en GitHub, y la factory depende de ellos.

| Ajuste | Valor | Por qué |
| --- | --- | --- |
| Estrategia de merge | Solo squash; merge commit y rebase desactivados | release-please lee el título del PR y los commits intermedios de la factory (`Refs #<ticket>`) no tienen que cumplir Conventional Commits. |
| Mensaje del squash | Título = título del PR; cuerpo = cuerpo del PR | El título del PR ya está validado por CI; el cuerpo trae los `Closes #<n>` que cierran los issues. |
| Borrar rama al mergear | Activado | Las ramas de integración y de ticket no quedan colgadas en el remoto. |
| Actions: crear y aprobar PRs | Activado (`Allow GitHub Actions to create and approve pull requests`) | Sin él, release-please no puede abrir el release PR y su workflow falla. |
| Protección de rama | No disponible | El repo es privado en plan gratuito. «CI es el gate» es una convención: se mergea solo con CI en verde. Pasar a un plan de pago o hacer público el repo habilitaría exigir los checks. |

Se aplicaron el 2026-12-02. Si el repo se recrea o se mueve, hay que repetirlos.

**Límite conocido: el release PR no tiene checks.** release-please abre y actualiza el release PR con `GITHUB_TOKEN`, y GitHub no dispara workflows por eventos generados con ese token. Por eso `ci` y `pr-title` no corren sobre el release PR. Hoy no bloquea nada porque no hay protección de rama ni checks requeridos. Si se habilitan checks requeridos, el release PR quedaría esperando checks que nunca llegan y no se podría mergear. En ese caso hay que darle a release-please un token que sí dispare workflows (un PAT o una GitHub App) con el input `token` de la action.
