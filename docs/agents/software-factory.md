# Software factory

Cómo llevar un issue `ready-for-agent` a un PR con los skills de Matt Pocock desde cualquier plataforma compatible (**Antigravity**, **Claude Code**, **Codex**, etc.). Las reglas de negocio y el flujo viven una sola vez en `AGENTS.md` y este documento; `.agents/` y `.claude/` son solo adaptadores finos de cada runtime.

```
/factory <n>        preflight: etiqueta, config del worktree, tests en verde
      │
/to-tickets <n>     desglose en tracer bullets ─► HumanEngineer aprueba ─► .factory/issue-<n>/tickets.json
      │
make factory ISSUE=<n>  valida tickets.json y lo publica ─► sub-issues del #n (el Driver frena ahí)
      │
/implement-spec <n> último paso del HumanEngineer ─► el hook inyecta las reglas de AGENTS.md
      │             frontera de tickets (blockedBy cerrados o con Refs #<blocker> en la rama)
      │               ├─ factory-implementer (worktree propio, tdd) × ticket listo
      │               └─ factory-merger ─► rama de integración ─► push, PR draft ─► nueva frontera
      │
      ├─ mattpocock-skills:code-review  Standards (AGENTS.md, glosario, ADRs, smells) ‖ Spec (issue)
      ├─ factory-implementer + factory-merger: corrige e integra todo lo del review
      └─ pr             cuerpo del PR ─► push ─► PR listo para review
                                                  └─ HumanEngineer revisa y mergea
```

## Mapeo por plataforma

| Pieza | Antigravity (`.agents/`) | Claude Code (`.claude/`) | Codex / otros |
| --- | --- | --- | --- |
| Reglas base (`factory-run`) | `AGENTS.md` (regla `always_on` nativa) | `CLAUDE.md` (`@AGENTS.md`) | `AGENTS.md` |
| Skill `/factory` | `.agents/skills/factory/SKILL.md` (canónico; habilita `swarm`) | `.claude/skills/factory/SKILL.md` (symlink al canónico) | `.agents/skills/factory/SKILL.md` |
| Implementer y merger | Workers de `swarm` (`impl-<ticket>` y `merger`) siguiendo `.agents/agents/*.md` | `.claude/agents/*.md` vía Agent/Task tool | `.agents/agents/*.md` o sesiones aisladas |
| Worktree del implementer | `swarm{action: "add", workspace: "share"}` (rama `factory/ticket-<n>`) | `isolation: "worktree"` en background | Worktree Git sobre `factory/ticket-<n>` |
| Worktree del merger | `swarm{action: "add", workspace: "inherit"}` (worker `merger` único, de a un ticket) | Worktree de integración (de a uno) | Worktree de integración (de a uno) |
| Subagentes de `code-review` / exploración con `git` o `gh` | `invoke_subagent` con `TypeName: "self"` y `Workspace: "inherit"` (el built-in `research` no tiene shell ni red) | Subagentes estándar del skill | Subagente con acceso a shell |
| Hook de inyección | `.agents/hooks.json` (`PreInvocation` → `.agents/hooks/inject-factory-rules.sh`) | `.claude/settings.json` (`UserPromptExpansion` + `PreToolUse` → `.claude/hooks/inject-factory-rules.sh`) | Carga directa de `AGENTS.md` |
| Aprobación inline de `/to-tickets` | Incluir `/implement-spec <n>` en el mensaje; el orquestador lee el `SKILL.md` de `implement-spec` | Incluir `/mattpocock-skills:implement-spec <n>` con prefijo para habilitar el Skill tool (si rechaza la forma corta, pedir el comando y no reproducir la corrida a mano) | Invocar `/implement-spec <n>` |

### Protocolo de `swarm` en Antigravity

En Antigravity, `invoke_subagent` solo expone tiers (`pro`/`flash`/`inherit`) sin nivel de thinking, por eso `.agents/skills/factory/SKILL.md` instruye explícitamente al orquestador a usar `swarm` para fijar modelo y effort exactos por worker:

1. **Resolver IDs de modelo.** En el preflight corré `swarm{action: "models", all: true}` y tomá los identificadores exactos de **Gemini 4 Carbon (Medium)** y **Gemini 4 Hydrogen (Extra)** (`xhigh`). Nombrá el swarm con `swarm{action: "title", title: "Factory issue #<n>"}`.
2. **Lanzar la primera frontera y cerrar el primer turno.** Por cada ticket desbloqueado lanzá `swarm{action: "add", name: "impl-<ticket>", model: "<Carbon Medium>", workspace: "share", brief: "..."}` apuntándolo a leer `.agents/agents/factory-implementer.md`, crear `factory/ticket-<ticket>` desde `factory/issue-<n>` y responder con `@coordinator [done] ...`. En el turno en que se crea el swarm todavía no están cargadas `read_board`/`post_message`/`swarm_wait`: terminá el turno ahí (mostrando `open_board` si vino) y esperá el wakeup automático.
3. **Integrar de a uno con `merger`.** Cuando un `impl-<ticket>` postea `[done]`, creá (la primera vez) o despertá con `post_message` a un único worker `merger` (`model: "<Hydrogen Extra>"`, `workspace: "inherit"`, siguiendo `.agents/agents/factory-merger.md`) pasándole de a una rama `factory/ticket-<ticket>` y pidiéndole responder `@coordinator [done] ...`.
4. **Limpieza segura de worktrees.** `swarm{action: "kill"}` borra el worktree `share` del worker: matá `impl-<ticket>` **únicamente después** de que `merger` haya integrado `factory/ticket-<ticket>` en `factory/issue-<n>`.
5. **Loop continuo.** Tras cada merge, pusheá `factory/issue-<n>`, abrí/actualizá el PR en draft, sumá nuevos `impl-<ticket>` para la nueva frontera y dormí con `swarm_wait{since: <último seq visto>}` hasta completar todos los tickets, el `code-review`, las correcciones (`impl-review` + `merger`) y el cierre de workers.

## Quién dispara qué

`to-tickets` e `implement-spec` tienen `disable-model-invocation: true`: solo corren si una persona escribe su comando. Por eso la corrida tiene tres comandos del HumanEngineer (`/factory`, `/to-tickets`, `/implement-spec`; si los sub-issues ya están creados, `/to-tickets` se saltea).

**`/to-tickets` ya no publica.** Por la regla de `AGENTS.md`, escribe el **Breakdown** en `.factory/issue-<n>/tickets.json` y lo publica `make factory ISSUE=<n>`, que crea los sub-issues con el marcador `<!-- factory:ticket <n>/<id> -->`, `ready-for-agent` y sus dependencias, y frena porque todavía no corre los tickets. Por eso la v1 (`/implement-spec <n>`) solo corre issues cuyos sub-issues ya estaban publicados: después de `/to-tickets`, corré `make factory ISSUE=<n>` para publicarlos y recién entonces `/implement-spec <n>`. Los skills que se invocan dentro de la corrida (`tdd`, `code-review`, `pr`, `domain-modeling`, `codebase-design`, `diagnosing-bugs`, `research`) los activan los agentes por nombre. `code-review` va siempre como `mattpocock-skills:code-review`: Claude Code trae un skill integrado con el mismo nombre y el nombre corto puede resolver a ese.

## Cómo llegan las reglas a la corrida

`implement-spec` es de Matt Pocock y se usa sin copiarlo ni editarlo. Las reglas de la corrida viven en `AGENTS.md`, entre los marcadores `factory-run:start` y `factory-run:end`, que es el único lugar donde se editan. Llegan por dos caminos:

1. **Carga del proyecto.** `AGENTS.md` se carga de forma nativa en Antigravity/Codex y a través de `CLAUDE.md` (`@AGENTS.md`) en Claude Code.
2. **Hook al invocar el skill.** Ambos hooks delegan la extracción y validación en un único script compartido: `docs/agents/extract-factory-rules.sh` (verifica marcadores, contenido no vacío y límite de 10.000 caracteres).
   - **Antigravity**: `.agents/hooks/inject-factory-rules.sh` (`PreInvocation`) inyecta la sección una vez por turno (deduplicando dentro del loop de herramientas) y frena con `terminationBehavior: "terminate"` si la validación falla.
   - **Claude Code**: `.claude/hooks/inject-factory-rules.sh` (`UserPromptExpansion` y `PreToolUse`) inyecta `additionalContext` o frena con `exit 2`.

El hook muestra `Factory run rules injected from AGENTS.md`. El aviso `Reglas de la factory cargadas` indica que el modelo vio las reglas, por cualquiera de los dos caminos.

Para probar ambos hooks:
- `bash .agents/hooks/inject-factory-rules_test.sh`
- `bash .claude/hooks/inject-factory-rules_test.sh`

**Checkout principal al día.** En sesiones lanzadas sobre un worktree secundario, el paso 2 de `/factory` compara `.agents/` o `.claude/` contra el checkout principal y para si difieren (`git pull --ff-only` en el checkout principal).

| Paso | Skill | Qué hace en este repo | Gate |
| --- | --- | --- | --- |
| Preflight | `/factory` | Controla que el issue tenga `ready-for-agent`, verifica `.agents/` o `.claude/` en worktrees y corre `make check` (o `go test -race ./...` si todavía no hay `Makefile` pero sí `go.mod`). | `make check` en verde |
| Desglose | `/to-tickets` | Tracer bullets con el vocabulario de `GLOSSARY.md`, escritos en `.factory/issue-<n>/tickets.json`. `make factory ISSUE=<n>` los publica como sub-issues con dependencias nativas. | HumanEngineer aprueba el desglose |
| Exploración | `research` (opcional) | Notas de APIs externas (adaptadores de `Store`, brokers, testcontainers) en `.factory/issue-<n>/research/`. | — |
| Ticket | `tdd` en `factory-implementer` | Red → green en los seams del issue; antes de reportar corre `make fmt` y `make check`. Si falta un dato, devuelve una Open question y el ticket pasa a `needs-info`. | `make check` en verde |
| Merge | `factory-merger` | Mergea el ticket en la rama de integración y corre `make check` y `make test-integration`. Si algo falla, usa `diagnosing-bugs`. | `make check` y `make test-integration` en verde |
| Review | `mattpocock-skills:code-review` | Standards contra `AGENTS.md`, `GLOSSARY.md` y `docs/adr/`, y Spec contra el issue, con punto fijo `origin/main`. | Hallazgos corregidos |
| PR | `pr` | Título en formato Conventional Commits (`feat: …`, `fix: …`, `ci: …`; lo valida CI y lo usa release-please) y cuerpo con Summary, Evidence y Merge Danger. | CI en verde; HumanEngineer revisa y mergea |

## Modelos

| Rol | Antigravity (`swarm`) | Claude Code (`.claude/agents/`) |
| --- | --- | --- |
| `factory-implementer` | **Gemini 4 Carbon (Medium)** | `claude-opus-5-5` (`medium`) |
| `factory-merger` | **Gemini 4 Hydrogen (Extra / `xhigh`)** | `claude-sonnet-5-5` (`medium`) |
| Orquestador, explorador y reviewers | El elegido en la sesión | El de la sesión |

El implementer decide cómo escribir el código y qué dato no puede completar. El merger integra, resuelve fricción de integración con máximo presupuesto de razonamiento (`Extra` / `xhigh` sobre Hydrogen en Antigravity) y corre toda la suite con `-race`; un bug propio del ticket vuelve a su implementer.

## Reglas que la factory agrega a los skills

- **Seams ya acordados.** `tdd` pide confirmar los seams antes de escribir tests. En un issue de este repo vienen en *Testing Decisions*, así que esa confirmación ya está dada. Un seam nuevo sí hay que preguntarlo, por el mismo camino que un dato faltante.
- **Frontera con tickets abiertos.** Los sub-issues quedan abiertos en GitHub hasta que entra el PR (Regla 4). Para saber qué tickets quedan desbloqueados tras cada merge, mirá los números de `blockedBy` de cada sub-issue y considerá resuelto cualquier blocker que ya figure en un commit `Refs #<blocker>` de la rama de integración.
- **Datos faltantes sin inferencia.** Si falta una decisión de contrato o dos tickets se contradicen, el implementer devuelve la pregunta, queda comentada en el ticket con etiqueta `needs-info` y la corrida sigue con lo que no depende de él. El HumanEngineer responde, vuelve a poner `ready-for-agent` y retoma con `/implement-spec <n>`.
- **Rama de integración.** Es la rama del worktree donde se corre `/implement-spec`. Cada ticket se trabaja en su propio worktree, en una rama dedicada (`factory/ticket-<n>`) que sale de la de integración.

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
