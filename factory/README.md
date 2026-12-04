# factory

El **Driver** determinista de la software factory v2 ([ADR «Factory v2»](../docs/factory/adr/0001-deterministic-driver-and-atomic-agents.md), vocabulario en [`docs/factory/GLOSSARY.md`](../docs/factory/GLOSSARY.md)). Es un módulo Go aparte, con su propio `go.mod`, que no se versiona ni se publica. `make check` y `make test-integration` lo recorren igual que a la librería.

> Estado: un **Direct Run** llega de punta a punta, desde el preflight hasta el PR listo para review, invocando a los **Atomic Agents** con `claude -p`. Volver a correr el comando es un **Resume**.

## Uso

Desde la raíz del repo:

```bash
make factory ISSUE=<n>
```

Compila y corre el **Driver** desde el código fuente sobre el issue `<n>`. Sin `ISSUE` (o con un valor que no es un número de issue) falla con un mensaje de uso. No forma parte de `make check`.

El exit code es 0 solo cuando el PR queda listo para review (o ya lo estaba). Si el **Run** frena, el mensaje dice la causa, el **Stage**, el **Attempt** y qué tenés que hacer.

## Preflight

Falla cerrado: no crea ramas ni publica nada en GitHub. Rechaza el issue si:

- no tiene la etiqueta `ready-for-agent`;
- su cuerpo no tiene un encabezado *Testing Decisions*;
- tiene sub-issues o un **Breakdown** local (`.factory/issue-<n>/tickets.json`): esta versión solo hace **Direct Runs**;
- el runtime de `FACTORY_RUNTIME` no está disponible o `gh` no está autenticado;
- la config es inválida;
- el **Gate** del ticket da rojo sobre la base: la rama del **Run** (`origin/factory/issue-<n>`) si ya existe en el remoto, o `origin/main` si no.

El **Gate** de la base corre en un worktree desprendido bajo `.factory/issue-<n>/worktrees/preflight`, que el **Driver** borra al terminar. Los logs de cada target quedan en `.factory/issue-<n>/preflight/<target>.log`.

## Stage de implementación

Después del preflight, el **Driver**:

1. Crea o actualiza el **Run Summary** en el issue.
2. Crea la rama `factory/issue-<n>` desde la base del preflight y su worktree en `.factory/issue-<n>/worktrees/run`.
3. Arma el **Brief** del **Implementer** con su prompt, plantilla y schema de [`roles/implementer/`](roles/implementer) (embebidos en el binario) y lo invoca por el runtime.
4. Valida el **Report** contra el schema por su cuenta. Si es `done`, corre el **Gate** del ticket en el worktree.
5. Con el **Gate** verde, commitea todo el worktree con `Refs #<n>`, el trailer `Factory-Run: <n>` y un `Behavior-Change:` por cada **Behavior Change** (un `done` sin diff queda como commit vacío), pushea la rama y abre el PR en draft con `Closes #<n>`.

Un **Report** fuera de schema, un `status` distinto de `done` o un **Gate** en rojo frenan el **Run** sin commitear.

Los commits salen con la identidad de git del checkout (`user.name` y `user.email`).

## Stage de review

Después de la implementación, con el PR en draft, el **Driver**:

1. Hace `git fetch` y calcula el punto fijo: el merge-base de la rama del **Run** con `origin/main`.
2. Invoca al **Reviewer** ([`roles/reviewer/`](roles/reviewer)) en el worktree del **Run**, con el punto fijo y el issue como spec. Sus **Findings** traen `axis` (`standards` o `spec`), `file`, `line` opcional, `summary` y `suggestion`, sin severidad. Un **Attempt** del **Reviewer** falla por `side_effect` si cambia `HEAD` o la rama, o si deja el worktree sucio; el siguiente arranca de un worktree recreado.
3. Si hay **Findings**, invoca al **Implementer** con todos ellos en la falla `findings`, con sus propios **Attempts** (`attempts.review`) y el **Gate** del ticket, que se agotan y frenan igual que en la implementación.
4. Commitea con `Refs #<n>`, `Factory-Run: <n>`, `Factory-Review: done` y un `Behavior-Change:` por cada **Behavior Change** de las correcciones (vacío si no hubo **Findings**) y pushea.

Hay una sola ronda: después de corregir no se vuelve a revisar. Si el **Implementer** de la ronda devuelve `open_question`, la pregunta va al issue, `ready-for-agent` pasa a `needs-info`, el PR queda en draft y no se commitea ninguna corrección de esa ronda.

## Stage de PR

Después del review, el **Driver**:

1. Invoca al **PR Writer** ([`roles/pr_writer/`](roles/pr_writer)) en el worktree del **Run**, con el issue, el punto fijo (para que lea el diff con `git diff`) y los trailers `Behavior-Change:` de los commits del **Run**, que el **Driver** lee de git. Su **Report** trae `title`, que el schema valida contra el formato Conventional Commits, y `summary`, `evidence` y `merge_danger` en markdown. Un **Attempt** del **PR Writer** falla por `side_effect` si cambia `HEAD` o la rama o si deja el worktree sucio, igual que el **Reviewer**. Sus **Attempts** son los de `attempts.pr`.
2. Pone el título y arma el cuerpo del PR: Summary, Evidence, Merge Danger y `Closes #<n>`, que regenera el **Driver**.
3. Corre el **Gate** del ticket una última vez (logs en `.factory/issue-<n>/pr/gate/`). En rojo, el **Run** frena con el PR en draft.
4. Marca el PR listo para review, sin esperar a CI.
5. Borra el worktree.

## Resume

Volver a correr `make factory ISSUE=<n>` en cualquier punto es un **Resume**: el **Driver** no guarda estado propio, sino que recalcula el **Run** desde GitHub y git en cada arranque y saltea los **Stages** que ya dejaron su marca:

| **Stage** | Se saltea si |
| --- | --- |
| Implementación | la rama del **Run** en el remoto tiene un commit `Refs #<n>` con `Factory-Run: <n>` y sin `Factory-Review`. |
| Review | la rama tiene un commit `Refs #<n>` con `Factory-Run: <n>` y `Factory-Review: done`. |
| PR | el PR de la rama está listo para review. Sobre un PR ya listo, el **Driver** termina con exit code 0 sin hacer nada: no invoca agentes, no commitea ni publica. |

En cada arranque el worktree se recrea desde la rama del remoto (`origin/factory/issue-<n>`, o `origin/main` si la rama todavía no existe): lo que quedó en el worktree de un **Run** frenado, incluidos commits locales sin pushear, se descarta.

Cómo retomar según la causa del freno:

- **Gate** agotado, `blocked`, timeout, **Report** fuera de schema (incluido un runtime que termina con error sin devolverlo) o efecto lateral prohibido: revisá el worktree y la auditoría que dejó el **Run**, destrabá la causa y volvé a correr el comando.
- `open_question`: contestá la pregunta en el issue, cambiá `needs-info` por `ready-for-agent` y volvé a correr el comando.

Un **Resume** funciona igual con `.factory/` borrada: el **Driver** nunca la lee para decidir.

## Run Summary

Un único comentario en el issue, con el marcador `<!-- factory:run-summary -->`, un bloque legible y un JSON embebido. Registra que es un **Direct Run**, cada **Attempt** con su resultado y su causa, los **Findings** por eje, las rondas de corrección, los tokens de entrada y de salida por **Role**, con el modelo y el runtime, la cantidad de **Resumes**, cada salida con su **Stage** y su causa (`pr_ready`, `blocked`, `open_question`, la causa del último **Attempt** de un **Stage** agotado o `error`), con el target que falló cuando la causa es `gate`, y el tiempo de reloj desde el primer arranque hasta el PR listo (`null` hasta entonces).

Se acumula entre **Resumes**: el **Driver** lee el comentario anterior solo para sumarle la medición, nunca para decidir un **Stage**. Si no lo puede leer, avisa y la medición arranca de cero. Si el runtime no informa los tokens, quedan en `null` con un aviso. Si el comentario no se puede publicar, el **Driver** avisa y el **Run** sigue: la medición nunca es un **Gate**.

## `FACTORY_RUNTIME`

Elige el runtime de los **Atomic Agents**. Hoy el único válido es `claude`, que también es el valor por defecto: cualquier otro valor frena el preflight. El preflight comprueba que el ejecutable que la config declara para ese runtime exista.

### `claude`

Cada **Attempt** es una invocación headless de `claude -p` (adapter [`claudecli`](claudecli)) en el worktree del **Run**:

- El **Brief** entero, con el prompt del **Role**, va por la entrada estándar.
- El modelo y el effort del **Role** salen de la config (`--model`, `--effort`), y el schema del **Report** va en `--json-schema`.
- La salida es JSON (`--output-format json`). El **Report** es su `structured_output`, o su `result` si no lo trae; el **Driver** lo valida contra el schema por su cuenta. Los tokens de entrada suman los no cacheados, los de creación de caché y los leídos de caché. Si la salida no trae tokens, quedan en `null`.
- Un exit code distinto de cero, una salida que no es JSON o una salida con `is_error` son errores del adapter, distintos de un **Report** fuera de schema.
- El timeout del **Role** lo aplica el **Driver** con el contexto de la invocación: cuando ese contexto termina, el adapter corta `claude` y todo lo que lanzó (corre en su propio grupo de procesos). Un error de `claude` que no es el timeout cuenta como **Attempt** fallido con causa `schema`.
- Permisos, como defensa extra (el control es el **Gate** de efectos laterales): nadie pregunta (`--permission-prompts none`); todos los **Roles** pueden usar skills, subagentes, `make` y `git status`, `diff`, `log`, `show` y `merge-base`, y tienen prohibidos commit, checkout, switch, reset, stash, merge, rebase, push y `gh`. El **Implementer** además edita archivos (`acceptEdits`). El **Reviewer** y el **PR Writer** no editan (`dontAsk`, sin `Edit` ni `Write`).
- La sesión no se guarda (`--no-session-persistence`).

## Config

[`config.json`](config.json) es la config versionada que el **Driver** carga y valida al arrancar. Una config inválida frena el **Run** con un mensaje que nombra el campo.

| Campo | Qué declara |
| --- | --- |
| `github.executable`, `github.repo` | El ejecutable de `gh` y el repo (`owner/name`) del adapter real de GitHub. |
| `runtimes.<runtime>.executable` | El ejecutable de cada runtime. Una ruta sin `/` se busca en el `PATH`. Los tests apuntan acá a un `claude` falso. |
| `roles.<role>.<runtime>` | `model`, `effort` y `timeout` (duración de Go, como `45m`) de cada **Role** (`implementer`, `reviewer`, `pr_writer`) en cada runtime declarado. |
| `attempts.<stage>` | **Attempts** de cada **Stage** (`implementation`, `review`, `pr`). Si falta, son 2. |
| `gate.targets` | Los targets de `make` que forman el **Gate** del ticket. La factory solo mira sus exit codes. |
| `gate.failure_log_lines` | Cuántas líneas del final del log de un target en rojo viajan en la falla. |

## `.factory/`

Carpeta local, ignorada por git, solo para auditoría: el **Driver** nunca la lee para decidir (salvo el **Breakdown** local, que hoy solo sirve para rechazar el issue). Se puede borrar en cualquier momento sin cambiar el resultado de un **Resume**. Cada arranque reemplaza los archivos de los **Attempts** con el mismo número.

```
.factory/issue-<n>/
├── preflight/<target>.log          # el Gate sobre la base
├── worktrees/run/                  # el worktree del Run (se borra con el PR listo)
├── pr/gate/<target>.log            # el Gate final
└── attempts/
    ├── implementation-<k>/         # cada Attempt del Implementer
    │   ├── brief.md                # el Brief del Attempt
    │   ├── report.json             # el Report crudo
    │   ├── tokens.json             # los tokens, o null
    │   └── gate/<target>.log       # el Gate del ticket
    ├── review-reviewer-<k>/        # cada Attempt del Reviewer (sin Gate)
    ├── review-implementer-<k>/     # cada Attempt de la ronda de correcciones
    └── pr-pr_writer-<k>/           # cada Attempt del PR Writer (sin Gate)
```
