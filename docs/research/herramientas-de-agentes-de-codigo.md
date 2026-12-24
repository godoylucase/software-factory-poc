# Herramientas de agentes de código y la software factory

## La pregunta

¿Para qué sirven pi, herdr, Orca y otras herramientas de agentes de código, y cómo se relacionan con la factory: son equivalentes, complementarias o extensibles?

## Fuentes y fecha

Consultadas el 2026-12-20.

- **pi**: documentación oficial de `earendil-works/pi` (antes `badlogic/pi-mono`), `packages/coding-agent/docs/`: `README.md`, `cli.md`, `sdk.md`, `rpc.md`, `json.md`, `skills.md`, `providers.md`, `security.md` y la primera parte de `extensions.md`.
- **herdr**: [README de `ogulcancelik/herdr`](https://github.com/ogulcancelik/herdr) y la guía de terceros [«A deep dive into Herdr»](https://flaviocopes.com/herdr/).
- **Orca**: [README de `stablyai/orca`](https://github.com/stablyai/orca) y la guía de terceros de [Better Stack](https://betterstack.com/community/guides/ai/orca-ai/).
- **La factory**: [ADR 0001](../../factory/docs/adr/0001-deterministic-driver-and-atomic-agents.md), [ADR 0006](../../factory/docs/adr/0006-isolated-atomic-agents.md), `factory/driver/runtime.go` y `factory/claudecli/claudecli.go`.

Ninguna de las tres herramientas se instaló ni se probó. Las de la sección [Otras herramientas](#otras-herramientas) salen de conocimiento previo, sin consultar fuentes.

## Las capas

Las herramientas se entienden mejor ordenadas por la parte del trabajo que resuelven:

```
┌─────────────────────────────────────────────────────────────┐
│ 4. Disparador y estado     GitHub Issues, Linear, Slack      │
├─────────────────────────────────────────────────────────────┤
│ 3. Orquestación            qué agente corre, cuándo, con qué │
│                            entrada, qué se verifica, qué se  │
│                            reintenta          ← el Driver    │
├─────────────────────────────────────────────────────────────┤
│ 2. Supervisión humana      ver N agentes, contestarles,      │
│                            revisar diffs   ← herdr, Orca(UI) │
├─────────────────────────────────────────────────────────────┤
│ 1. Harness (el agente)     bucle modelo → tools → modelo,    │
│                            leer/editar/bash ← claude, pi     │
├─────────────────────────────────────────────────────────────┤
│ 0. Modelo                  Opus, Sonnet, GPT, Gemini…        │
└─────────────────────────────────────────────────────────────┘
```

La pregunta que más separa a unas herramientas de otras es **quién decide el flujo**:

- **Orquestación agéntica**: un agente lee la tarea y decide cómo partirla, a quién delegar y cuándo terminó.
- **Orquestación determinista**: código común decide las etapas y el agente resuelve un paso acotado. Es la de la factory, por la decisión del ADR 0001.

## La factory, como referencia

- **Capa 3, determinista.** El **Driver** en Go lleva un issue `ready-for-agent` hasta un PR. Recorre **Stages** fijas y cada **Role** corre como **Atomic Agent** headless con `claude -p`.
- **Contrato estrecho.** Entra un **Brief**, sale un **Report** validado contra un JSON Schema, y el único efecto lateral permitido es editar el worktree. Commit, push, `gh` y las etiquetas son trabajo del **Driver**.
- **Gates y Attempts.** `make check` y la comprobación de `HEAD` y la rama deciden si un paso pasó. Si falla, se reintenta hasta un límite configurado.
- **Medición.** Tokens de cada **Attempt** con el cache separado, **Run Summary** en el issue y autonomy score.
- **Sin humano en el medio.** El humano entra con el issue, con el PR o cuando el **Run** frena con `needs-info`.

## pi: capa 1, un harness

**Qué es.** Un agente de código de terminal, como Claude Code o Codex CLI, minimalista a propósito. TypeScript sobre Node 22.19+, open source, binario `pi`.

- Tools incluidas: `read`, `bash`, `edit`, `write` (habilitadas por defecto), y `grep`, `find`, `ls` opcionales.
- Muchos proveedores de modelos, elegidos con `--provider` y `--model`, y `--thinking off…max`.
- No tiene subagentes ni plan mode. El README dice que «skips features like sub-agents and plan mode».
- Tiene MCP nativo (`pi mcp add`, `.pi/mcp.json`) y skills en `SKILL.md`, que busca en `.agents/skills/` y en sus propios directorios. No lee plugins de Claude.

**Cómo se usa de forma programática.**

- `-p` imprime el texto final.
- `--mode json` emite cada evento en JSONL. `message_update` trae el uso con `input`, `output`, `cacheRead`, `cacheWrite` y el costo.
- `--mode rpc` deja un proceso vivo que recibe comandos JSONL por stdin. Hay que esperar `agent_settled`, no `agent_end`.
- SDK de TypeScript: `createAgentSession()` devuelve una sesión con `prompt`, `subscribe` y `dispose`.
- Para aislarlo: `--no-session`, `--no-extensions`, `--no-skills`, `--no-context-files`, `--no-prompt-templates`, `--no-mcp`, `--agent-dir`.

**Cómo se extiende.** Extensiones en TypeScript, cargadas con jiti sin compilar, por `-e <ruta>` o desde `.pi/extensions/`. Una extensión puede:

- Registrar tools propias con un schema TypeBox, con `pi.registerTool`.
- Interceptar cada llamada a una tool con el evento `tool_call` y bloquearla devolviendo `{ block: true, reason }`.

**Seguridad.** No tiene sandbox ni pide aprobación antes de cada tool. Su documentación recomienda correrlo dentro de un contenedor o una VM. En los modos `-p`, `json` y `rpc` no puede mostrar el aviso de confianza del proyecto: se decide con `--approve` o `--no-approve`.

**Relación con la factory: equivalente a `claude` y extensible.** Es la pieza que el **Driver** invoca, no compite con él. Entraría como un adapter nuevo del seam `driver.Runtime`, que el ADR 0001 ya prevé. Lo que hoy da `claude -p` y pi no trae se cubre así:

| Hoy con `claude` | Con `pi` |
|---|---|
| `--json-schema` para el **Report** | Una tool `submit_report` registrada por una extensión de la factory, con el schema del **Role**. |
| `--allowedTools` / `--disallowedTools` con patrones `Bash(git push *)` | `--tools` por herramienta, más una extensión que bloquee `git commit`, `git push`, `gh` y demás con `tool_call`. |
| Aislamiento del ADR 0006 | Los flags `--no-*` y `--agent-dir`. `AGENTS.md` y `CLAUDE.md` del cliente se cargan igual. |
| `mattpocock-skills` por `--plugin-dir` | Apuntar pi a los `SKILL.md` del plugin. Falta ver si funcionan fuera de Claude Code. |
| Tool `Agent` para subagentes | No hay. Los skills que reparten trabajo en subagentes se degradan o necesitan una extensión. |

Hay cuatro formas de armar el adapter: la CLI de una sola vez con el **Report** en el texto final, la CLI con una extensión de la factory, `--mode rpc` con un proceso vivo por **Attempt**, o un programa propio con el SDK. La segunda es la que mejor mantiene el contrato estrecho sin sumar un proceso propio.

## herdr: capa 2, un multiplexor de terminal para agentes

**Qué es.** Un tmux pensado para agentes, en Rust, un solo binario, Apache-2.0. Corre dentro de la terminal y maneja workspaces, tabs y panes.

- **Un servidor dueño de las terminales.** Un proceso en segundo plano es dueño de los PTY. Te desconectás, los agentes siguen, y te reconectás desde otra terminal o por SSH (`herdr --remote <host>`).
- **Sabe en qué estado está cada agente** (`working`, `blocked`, `done`, `idle`, `unknown`) sin que el agente coopere: mira el proceso en primer plano y compara el final de la pantalla con patrones de cada agente. Con `herdr integration install <agent>` instala hooks que además permiten retomar la conversación después de un reinicio.
- **Agentes reconocidos**: Claude Code, Codex, pi, OpenCode, GitHub Copilot CLI, Devin, Kimi, Droid, Cursor y Grok.
- **Se puede manejar desde scripts**, con una CLI y un socket local que devuelven JSON: `herdr agent prompt <name> "…" --wait`, `herdr agent wait <name> --until blocked`, `herdr pane read`, `herdr workspace create`.
- **Plugins** definidos con `herdr-plugin.toml`, y avisos al sistema operativo.

**Qué no hace.** No orquesta: no guarda tareas, políticas de aprobación ni historial. No aísla archivos, así que dos panes en el mismo directorio pueden pisarse. No se integra con GitHub.

**Relación con la factory: complementaria solo alrededor de ella.**

- herdr existe para supervisar agentes **interactivos**. La factory corre agentes **headless**: no hay pantalla que mirar ni a la que contestarle, y el **Driver** ya conoce el estado de cada **Attempt** porque el proceso termina y devuelve un **Report**.
- Sirve para lo que queda alrededor: ver varios `make factory` en paralelo, o trabajar a mano en los issues `ready-for-human` mientras la factory avanza con los otros.
- No conviene como runtime. Con `herdr agent prompt --wait` y `pane read` se podría, pero el resultado se lee de una pantalla y no de un **Report** validado.

## Orca: capas 2, 3 y 4, un entorno de escritorio para muchos agentes

**Qué es.** Una app de escritorio para macOS, Windows y Linux, con app móvil, MIT. Su base es la capa 2:

- Corre **cualquier agente de CLI** en terminales, más de 30, con un worktree por tarea.
- Vista de diffs, comentarios sobre líneas que se le devuelven al agente, borradores de commits y PRs, y tareas de GitHub y Linear en un solo lugar.
- Navegador integrado, servidores remotos por SSH o una VM por worktree, y avisos al celular cuando un agente necesita algo.

**Arriba de eso suma automatización:**

- **Orchestrate**: un agente recibe una tarea grande, la parte y lanza otros agentes en sus propios worktrees. Es orquestación **agéntica**.
- **Bots**: se piden desde Slack, Linear o GitHub y, según el README, vuelven con «a tested pull request». Corren sobre el Claude Code o el Codex del usuario y se disparan por horario, por un PR abierto, por un check que falla o por un webhook.
- **CLI `orca`**, que los propios agentes usan para crear worktrees y lanzar otros agentes.

**Relación con la factory: es la de mayor solapamiento, y en parte compite.** Un Bot disparado desde GitHub hace lo mismo que `make factory ISSUE=<n>`. La diferencia está en cómo:

| | La factory | Orca Bots / Orchestrate |
|---|---|---|
| Quién parte el trabajo | Código: `/to-tickets` arma el **Breakdown** y el **Driver** lo recorre | Un agente lo decide en el momento |
| Verificación | **Gates** explícitos (`make check`, `HEAD` y rama) | No está documentada; «tested» es copy de marketing |
| Salida del agente | **Report** validado por schema | Lo que el agente deja en el worktree o el PR |
| Git y GitHub | Solo el **Driver** | El agente, por su cuenta |
| Medición | Tokens por **Attempt**, **Run Summary**, autonomy score | Uso de la cuenta, sin métricas por tarea documentadas |
| Supervisión humana | Mínima, por diseño | Es el centro del producto |

Como complemento, Orca puede ser la mesa de trabajo para revisar los PRs que abre la factory y para los issues que todavía no están listos para ir sin supervisión. Como reemplazo, solo tiene sentido si se cambia control y medición por flexibilidad.

## Otras herramientas

No se consultaron fuentes para esta sección: sale de conocimiento previo y hay que verificar su estado actual antes de apoyarse en ella.

- **Capa 1, harnesses**, candidatos a runtime de la factory: Codex CLI (`codex exec`) y Antigravity (`agy -p`), que ya prevé el ADR 0001; OpenCode; Aider, que hace commits por su cuenta y choca con la regla del worktree como único efecto lateral; Goose.
- **Capa 2, supervisión**, complementarias: Claude Squad (tmux y worktrees), Conductor (app de Mac para varios Claude Code), Vibe Kanban (un tablero donde cada tarjeta lanza un agente en su worktree).
- **Capas 3 y 4, de issue a PR**, pares para comparar diseño: GitHub Copilot coding agent, Claude Code GitHub Action (`anthropics/claude-code-action`), OpenHands, Devin, Factory.ai.
- **Piezas para construir una capa 3 propia**: Claude Agent SDK, el SDK de pi, OpenAI Agents SDK.

## Resumen

| Herramienta | Capa | Respecto a la factory |
|---|---|---|
| **pi** | 1, harness | **Equivalente** a `claude`. Runtime alternativo, adaptable con extensiones. |
| **herdr** | 2, supervisión | **Complementaria** alrededor de la factory. No sirve como pieza interna. |
| **Orca** | 2, 3 y 4 | **Se solapa y compite**. Puede complementarla como mesa de revisión. |
| Codex, OpenCode, Goose | 1 | Equivalentes, candidatas a runtime. |
| Claude Squad, Conductor, Vibe Kanban | 2 | Complementarias. |
| Copilot agent, claude-code-action, OpenHands, Devin | 3 y 4 | Pares para comparar diseño. |

## Conclusión

Lo que distingue a la factory es la combinación de orquestación determinista, un contrato estrecho con el agente, **Gates** verificables y medición por **Run**. La mayoría de las herramientas de capas 2 y 3 apuestan a lo contrario: más autonomía del agente y más presencia humana.

## Preguntas abiertas

- ¿pi acepta la suscripción de Claude Pro/Max, y los términos de Anthropic lo permiten en un harness de terceros? Sin eso, cada **Run** con pi se paga con API key. La respuesta estaría en `subscriptions.md` de pi, que no se leyó.
- ¿Los skills de `mattpocock-skills` funcionan en pi sin subagentes?
- ¿Cuánto baja el piso de tokens de cada **Attempt** con pi frente al de `claude` (≈31k según el ADR 0006)? Se respondería con un spike del adapter.
- ¿Qué verificación hace un Bot de Orca antes de abrir el PR? La documentación de seguridad de Bots no se leyó.
