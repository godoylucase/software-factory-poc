# `FACTORY_RUNTIME`

Elige el runtime de los **Atomic Agents**. Hoy el único válido es `claude`, que también es el valor por defecto: cualquier otro valor frena el preflight. El preflight comprueba que el ejecutable que la config declara para ese runtime exista.

## `claude`

Cada **Attempt** es una invocación headless de `claude -p` (adapter [`claudecli`](../../claudecli)) en el worktree del **Run**, o en el del ticket para la implementación y la integración de un ticket de un **Run** con **Breakdown**:

- El **Brief** entero, con el prompt del **Role**, va por la entrada estándar.
- El modelo y el effort del **Role** salen de la config (`--model`, `--effort`), y el schema del **Report** va en `--json-schema`.
- Cada invocación pide el razonamiento resumido con `--settings '{"showThinkingSummaries":true}'`, en todos los **Roles**: sin eso la API lo omite y los bloques `thinking` del transcript llegan con la firma sola, sin texto.
- Cada **Atomic Agent** corre aislado de la configuración personal de quien lanza el **Driver** ([ADR 0006](../adr/0006-isolated-atomic-agents.md)), con estos flags:
  - `--strict-mcp-config`: sin los servidores MCP del usuario ni los de claude.ai. Solo los del [`.mcp.json` del cliente](contrato-del-cliente.md#contrato-del-cliente), si existe en la raíz del worktree, que van en `--mcp-config <ruta absoluta>`.
  - `--setting-sources project`: solo los settings del proyecto, sin los plugins, los hooks ni el `CLAUDE.md` de usuario, ni `.claude/settings.local.json`. El `CLAUDE.md` del repo sí carga.
  - `--plugin-dir <installPath>` del plugin `mattpocock-skills`, para que los **Roles** invoquen sus skills por nombre. El adapter lo lee de `claude plugin list --json` en el worktree antes de cada invocación: la entrada activa, la de la versión `1.3.1` si hay más de una activa y si no la primera. Sin ninguna activa, no lanza `claude` y el **Driver** frena sin más **Attempts**.

  No usa `--bare`, que no lee el login de claude.ai, ni `--disable-slash-commands`, que apaga los skills de los **Roles**.
- La salida es un evento JSON por línea (`--output-format stream-json --verbose`): mensajes, tool calls y sus resultados. Cada línea va al [transcript del **Attempt**](#seguir-un-attempt-en-vivo) a medida que llega. El evento `"type": "result"` trae el **Report**, los tokens y el error; no siempre es la última línea (después pueden llegar eventos `system`) y, si llega más de uno, vale el último. El **Report** es el último `structured_output` que haya llegado, aunque esté en un evento `result` anterior: cuando un subagente en segundo plano termina después del **Report**, claude le da al **Role** otro turno, que puede cerrar con un `result` en prosa. Si ningún evento `result` trae `structured_output`, el **Report** es el `result` del último; el **Driver** lo valida contra el schema por su cuenta.
- Los tokens salen de `modelUsage` del último evento `result`, que trae lo que consumió toda la invocación, por modelo y con los subagentes incluidos. Cada tipo de entrada se suma por separado sobre todos los modelos: los nuevos de `inputTokens`, la escritura de cache de `cacheCreationInputTokens` y la lectura de cache de `cacheReadInputTokens`; los de salida suman `outputTokens`. Los eventos `result` anteriores no se suman: el último ya trae el acumulado. Si `modelUsage` falta o está vacío, salen de `usage`, que no incluye a los subagentes, con la misma regla (`input_tokens`, `cache_creation_input_tokens` y `cache_read_input_tokens`), y si tampoco hay `usage` quedan en `null`. El total se anota bajo el modelo configurado del **Role**, aunque un subagente haya usado otro modelo. Antes los tokens salían siempre de `usage`, así que las cifras de **Runs** anteriores cuentan de menos los **Attempts** con subagentes y no son comparables con las nuevas.
- Un exit code distinto de cero, una salida sin evento `result` o un evento `result` con `is_error` son una [falla `runtime`](implementacion.md#falla-runtime), distinta de un **Report** fuera de schema. El adapter lee la salida aunque el exit code sea distinto de cero y decide si reintentar:

  | Salida de `claude` | Qué hace el **Driver** |
  | --- | --- |
  | Sin un evento `result` legible (incluido un `claude` que no llega a arrancar, un error del adapter antes de lanzarlo o una salida que no es JSON) | Frena sin más **Attempts**, con el stderr de `claude`. |
  | Evento `result` con error y `api_error_status` 4xx distinto de 408 y 429 (por ejemplo, un modelo que no existe) | Frena sin más **Attempts**, con el `result` del evento. |
  | Cualquier otro error con evento `result`: 408, 429, 5xx o sin `api_error_status` | Reintenta mientras queden **Attempts**. |

  Si el evento `result` con error trae `modelUsage` o `usage`, sus tokens cuentan igual, con la misma regla; sin evento `result` quedan en `null`.
- El timeout del **Role** lo aplica el **Driver** con el contexto de la invocación: cuando ese contexto termina (por timeout o porque el **Driver** se interrumpe), el adapter corta `claude` y todo lo que lanzó. `claude` corre en su propio grupo de procesos, pero lanza cada comando de su herramienta Bash en otro grupo, así que cortar solo su grupo dejaría vivos el shell, `make` o los tests. Por eso el corte va en dos pasos:
  1. Le manda SIGTERM al grupo de `claude`, que así termina sus propios comandos, y le da hasta 5 segundos para salir.
  2. Cuando `claude` sale, o al vencer ese plazo, manda SIGKILL a su grupo y a cada descendiente que vio mientras `claude` vivía (los busca con `ps`, en macOS y en Linux), estén en el grupo que estén, junto con los descendientes de esos.

  Después espera a que no quede vivo ninguno de esos procesos, pero como mucho 5 segundos más: si alguno sigue vivo al vencer ese plazo, la invocación vuelve igual y no avisa. Así vuelve en unos segundos aunque `claude` ignore la señal. Hay casos que el corte no alcanza, y tampoco los avisa:
  - Un proceso que se desligó a propósito del árbol de `claude` antes del corte.
  - Si `ps` falla, el adapter no ve los descendientes y solo corta el grupo de `claude`.
  - Si `claude` sale por su cuenta justo cuando termina el contexto, el adapter ya no puede buscar sus descendientes y solo corta su grupo.

  Un **Attempt** cortado es un corte aunque `claude` salga con código 0 o alcance a emitir un evento `result`: el error envuelve el del contexto, y el timeout cuenta como **Attempt** fallido con causa `timeout`, no `runtime`.

  El timeout no cuenta el tiempo con la máquina suspendida, igual que la [duración de un **Attempt**](auditoria.md#run-summary): se observó en macOS, donde un **Attempt** que cruza una suspensión puede seguir corriendo bastante más que su timeout en la hora de reloj.
- Permisos, como defensa extra (el control es el **Gate** de efectos laterales): nadie pregunta (`--permission-prompts none`); todos los **Roles** pueden usar skills, subagentes y `git status`, `diff`, `log`, `show` y `merge-base`, y tienen prohibidos commit, checkout, switch, reset, stash, merge, rebase, push y `gh`. Ningún **Role** puede usar `ScheduleWakeup`: una invocación es de una sola pasada, y un despertar le da otro turno después del **Report**. El **Implementer** además corre `make`, marca resuelto un conflicto con `git add <archivo>` y edita archivos (`acceptEdits`), salvo los de `.claude/`: `claude -p` pide aprobación para editarlos aunque una regla los permita, y un **Atomic Agent** no tiene a quién preguntarle. El adapter declara `.claude/` como directorio protegido, y el [preflight](preflight.md#preflight) rechaza el issue que nombra una ruta adentro. El **Reviewer** y el **PR Writer** no editan (`dontAsk`, sin `Edit` ni `Write`) ni corren `make` ni `git add`; `make` ejecuta código con todos los permisos de quien lanzó el **Driver**: ninguno lo necesita, porque el **Driver** corre el **Gate** antes del review y después del **PR Writer**. Con `dontAsk`, lo que no está permitido queda denegado.
- La sesión no se guarda (`--no-session-persistence`): el registro de lo que hizo el **Atomic Agent** es el transcript del **Attempt**.

## Seguir un Attempt en vivo

Cada **Attempt** escribe sus eventos (mensajes, tool calls y sus resultados) en `events.jsonl`, en su carpeta de [`.factory/`](auditoria.md#factory), a medida que ocurren. El **Driver** le pasa el destino al runtime: solo él conoce las carpetas de `.factory/`. Para seguir el **Attempt** que corre:

```sh
tail -f .factory/issue-<n>/attempts/resume-<r>/<attempt>/events.jsonl | jq .
```

Lo escrito queda en el archivo aunque el **Attempt** falle, se corte por timeout o termine sin evento `result`, así que sirve también para auditarlo después. Si el transcript no se puede crear o escribir, el **Driver** avisa en el **Run Summary** y el **Attempt** da el mismo resultado: el transcript nunca es un **Gate**. Solo el runtime `claude` escribe eventos.

El aviso de un transcript que falla va al **Run Summary** y al [log](uso.md#log), una vez por **Attempt** y al terminar ese **Attempt**; no hay aviso en vivo. Quien sigue un **Attempt** en vivo nota la falla porque `events.jsonl` deja de crecer, o no existe; desde la primera escritura que falla, el **Driver** descarta el resto de los eventos de ese **Attempt**.
