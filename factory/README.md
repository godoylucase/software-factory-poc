# factory

El **Driver** determinista de la software factory v2 ([ADR «Factory v2»](docs/adr/0001-deterministic-driver-and-atomic-agents.md), vocabulario en [`GLOSSARY.md`](GLOSSARY.md); la frontera con el resto del repo, en el [ADR «Frontera de la factory»](docs/adr/0002-factory-boundary.md)). Es un módulo Go aparte, con su propio `go.mod`, que no se versiona ni se publica. Tiene su propio `Makefile` y se verifica sola: quien la cambia lee primero [`AGENTS.md`](AGENTS.md). Lo que un proyecto necesita para usarla está en el [Contrato del cliente](#contrato-del-cliente).

> Estado: el **Driver** corre **Direct Runs** y **Runs** con **Breakdown** de punta a punta, desde el preflight hasta el PR listo para review, invocando a los **Atomic Agents** con `claude -p`. Volver a correr el comando es un **Resume**.

Un issue sin **Breakdown** local (`.factory/issue-<n>/tickets.json`) y sin sub-issues corre como **Direct Run**: su único ticket es el propio issue. Con alguno de los dos, corre como **Run** con **Breakdown**: el **Driver** publica los tickets como sub-issues, los implementa en paralelo, los integra de a uno en la rama del **Run** y después hace el review y el PR igual que en un **Direct Run**.

## Uso

Desde la raíz del repo:

```bash
make factory ISSUE=<n>
```

Compila y corre el **Driver** desde el código fuente sobre el issue `<n>`. Sin `ISSUE` (o con un valor que no es un número de issue) falla con un mensaje de uso. No forma parte de `make check`.

### Un Run no lanza otro

El **Driver** pone `FACTORY_RUN=<n>` en su entorno, así que la heredan todos los procesos que lanza: el **Gate**, los **Atomic Agents**, `git` y `gh`. Si al arrancar ya encuentra `FACTORY_RUN` con un valor, falla en el acto, antes de leer la config, tocar el repo o hablar con GitHub: dice que ya hay un **Driver** corriendo para el issue de la marca y que un **Run** no puede lanzar otro. Si la variable quedó en tu shell por error, borrala (`unset FACTORY_RUN`) y volvé a correr.

Además borra de su entorno las variables que le pasa make (`MAKEFLAGS`, `MFLAGS`, `MAKELEVEL`, `MAKEOVERRIDES` e `ISSUE`), para que un `make` dentro del **Gate** no herede el `ISSUE` del **Run**.

El exit code es 0 solo cuando el PR queda listo para review (o ya lo estaba). Si el **Run** frena, el mensaje dice la causa, el **Stage**, el **Attempt** y qué tenés que hacer.

### Log

Todo lo que el **Driver** informa sale por un único logger (`log/slog`, formato texto): cada línea lleva su hora (`time=`), su nivel (`level=INFO`, `WARN` o `ERROR`) y el mensaje en español. El log se ve en la terminal y además se agrega al final de `.factory/issue-<n>/driver.log`, un archivo por issue que acumula todos los arranques: ninguno borra lo que escribió otro, y el **Driver** no lo rota ni lo borra.

- Con nivel `INFO`: el preflight en verde, el PR listo, cada ticket que arranca en un **Run** con **Breakdown**, y el comienzo y el final de cada **Attempt**. Las dos líneas de un **Attempt** llevan su **Stage**, su **Role**, su ticket (el propio issue en un **Direct Run** y en los **Stages** de review y PR), su número y su **Resume**, y la del final suma su resultado (`outcome`) y, si falló, su causa (`cause`) y el target que falló (`target`). Un **Attempt** cortado antes de tener resultado, por ejemplo porque se canceló el **Run**, termina con `outcome=error` y el error.
- Con nivel `WARN`: cada aviso que entra en el [**Run Summary**](#run-summary) y el aviso de un **Run Summary** que no se pudo publicar.
- Con nivel `ERROR`: la causa por la que frena el **Run**, incluida una falla del preflight.

Los errores anteriores a conocer el issue (argumentos inválidos o el [guard de un **Run** dentro de otro](#un-run-no-lanza-otro)) van solo a la terminal, sin formato de log, y no crean ningún archivo.

El log nunca es un **Gate**: si `driver.log` no se puede abrir o escribir, el **Driver** avisa en la terminal, sigue solo con ella y el **Run** da el mismo resultado. El **Driver** nunca lee `driver.log` para decidir. El transcript de cada **Attempt** (`events.jsonl`) y los logs del **Gate** van aparte, en sus carpetas de [`.factory/`](#factory).

## Contrato del cliente

Un cliente es el repo sobre el que corre el **Driver**: el que tiene los issues, la rama base y el **Gate**. El **Driver** da por hecho todo lo de esta lista y no lo configura. Lo que el preflight comprueba frena el **Run** antes de empezar; lo demás falla más tarde, o hace que los **Atomic Agents** trabajen sin las instrucciones que esperan.

**En el repo**

- **Un target `make factory`** que reciba el issue en `ISSUE` y corra el **Driver** con `-issue`, `-repo` (la raíz del repo cliente) y `-config`. Los mensajes del **Driver** lo nombran para retomar un **Run** (`make factory ISSUE=<n>`), así que tiene que existir con ese nombre. Como el **Driver** corre desde el código fuente (`go run ./cmd/factory`), hace falta el toolchain de Go que pide `go.mod`. Sin `ISSUE`, o con un valor que no es un número de issue, conviene que falle con el mensaje de uso sin lanzar el **Driver**.
- **La config del Driver**, versionada en el repo (por convención, `factory.json` en la raíz del repo cliente: es el valor por defecto de `-config`). Parte de [`config.example.json`](config.example.json); los campos están en [Config](#config).
- **Los targets de `gate.targets`** en el `Makefile` de la raíz. El **Driver** corre `make <target>` en cada worktree y solo mira el exit code: un target que da verde sin verificar nada deja pasar cualquier cambio. El preflight los corre sobre la base, así que tienen que estar en verde ahí.
- **`AGENTS.md` y `CODING_STANDARDS.md` en la raíz.** Son los context pointers de cada **Brief**, con `AGENTS.md` primero. Los **Roles** leen ahí las convenciones y los comandos de calidad del proyecto, y el **Implementer** decide con `CODING_STANDARDS.md` lo que el spec no fija. El **Driver** no comprueba que existan.
- **`.factory/` ignorada por git.** Ahí van los worktrees del **Run**, el **Breakdown** local y la auditoría de cada **Attempt**; sin ignorarla, quedan como cambios sin versionar del checkout.

**En GitHub**

- **`main` como rama base.** El **Driver** crea la rama del **Run** desde `origin/main`, calcula el punto fijo del review contra `origin/main` y abre el PR contra `main`. El remoto se llama `origin`.
- **Las etiquetas `ready-for-agent` y `needs-info`.** El preflight exige `ready-for-agent` en el issue; un ticket solo entra en la frontera con ella. El **Driver** la cambia por `needs-info` cuando un **Implementer** devuelve `open_question`.
- **Una sección *Testing Decisions* en el issue**: un encabezado de markdown con ese texto, de cualquier nivel. El preflight rechaza el issue sin ella.

**Si usa Breakdown**

- **La regla de `/to-tickets`.** El skill `/to-tickets` publica los tickets por su cuenta; con la factory no tiene que publicar nada, sino escribir el **Breakdown** en `.factory/issue-<n>/tickets.json` según [`driver/tickets.schema.json`](driver/tickets.schema.json) (ver [Breakdown](#breakdown)). El cliente lo dice en su `AGENTS.md`, porque es lo que lee quien corre `/to-tickets`.

**En la máquina de quien corre el Run**

- **`gh` autenticado** contra el repo de `github.repo`. El preflight corre `gh auth status`.
- **El CLI del runtime** de `FACTORY_RUNTIME` (hoy `claude`), en el ejecutable que declara la config. El preflight comprueba que exista.
- **El plugin `mattpocock-skills`** en ese runtime. Los prompts de los **Roles** invocan sus skills por nombre: `mattpocock-skills:tdd` (**Implementer**), `mattpocock-skills:code-review` (**Reviewer**) y `mattpocock-skills:pr` (**PR Writer**). El **Driver** no comprueba que esté.
- **Una identidad de git** (`user.name` y `user.email`) en el checkout: los commits del **Run** salen con ella.

## Preflight

Falla cerrado: no crea ramas ni publica nada en GitHub. Rechaza el issue si:

- no tiene la etiqueta `ready-for-agent`;
- su cuerpo no tiene un encabezado *Testing Decisions*;
- su **Breakdown** local (`.factory/issue-<n>/tickets.json`) es inválido: no cumple el schema, repite un `id`, un `blocked_by` apunta a un `id` que no existe o los `blocked_by` forman un ciclo (ver [Breakdown](#breakdown));
- tiene sub-issues sin el marcador del **Driver** y su **Breakdown** todavía no está publicado: hay que sacarlos del issue;
- no se pueden leer sus sub-issues o el comentario que marca el **Breakdown** como publicado;
- el runtime de `FACTORY_RUNTIME` no está disponible o `gh` no está autenticado;
- la config es inválida;
- el **Gate** del ticket da rojo sobre la base: la rama del **Run** (`origin/factory/issue-<n>`) si ya existe en el remoto, o `origin/main` si no.

El **Gate** de la base corre en un worktree desprendido bajo `.factory/issue-<n>/worktrees/preflight`, que el **Driver** borra al terminar. Los logs de cada target quedan en `.factory/issue-<n>/preflight/<target>.log`.

## Breakdown

Un **Breakdown** arranca local: `/to-tickets <n>` no publica nada, sino que escribe el **Breakdown** aprobado en `.factory/issue-<n>/tickets.json`. El **Driver** lo lee de `.factory/` del checkout desde el que corre `make factory`, así que `/to-tickets` tiene que correr en ese mismo checkout: un `tickets.json` escrito en otro worktree no existe para el **Driver**, que correría el issue como **Direct Run**.

El archivo cumple [`driver/tickets.schema.json`](driver/tickets.schema.json), que va embebido en el binario: un objeto con `tickets`, una lista no vacía de tickets, cada uno con exactamente estos campos:

| Campo | Qué es |
| --- | --- |
| `id` | Identificador local del ticket: empieza con una letra o un dígito y sigue con letras, dígitos, `.`, `_` o `-`. |
| `title` | El título del sub-issue (no vacío). |
| `body` | El cuerpo del sub-issue (no vacío). |
| `blocked_by` | Los `id` de los tickets que lo bloquean (puede estar vacía). |

```json
{
  "tickets": [
    {"id": "core", "title": "…", "body": "…", "blocked_by": []},
    {"id": "docs", "title": "…", "body": "…", "blocked_by": ["core"]}
  ]
}
```

El preflight valida el archivo contra el schema y, además, lo que el schema no puede: que los `id` sean únicos, que cada `blocked_by` nombre un ticket del archivo y que las dependencias no tengan ciclos (el mensaje muestra el ciclo, como `"a" → "b" → "a"`). Un `tickets.json` inválido frena el preflight con la ruta del archivo y la causa, aunque el **Breakdown** ya esté publicado.

## Stage de publicación

Es el primer **Stage** de un **Run** con **Breakdown**, sin **Attempts**. Mientras el issue no tenga el comentario con el marcador `<!-- factory:breakdown-published -->`, el **Driver**:

1. Crea, en el orden del archivo, cada ticket de `tickets.json` que todavía no tiene su sub-issue, con `ready-for-agent` y el marcador `<!-- factory:ticket <n>/<id> -->` al final del cuerpo. El marcador es lo que lo identifica: un ticket que ya tiene un sub-issue con su marcador no se vuelve a crear.
2. Marca cada `blocked_by` como dependencia nativa de GitHub (el sub-issue queda bloqueado por el de su bloqueante), salvo las que ya existen.
3. Deja en el issue el comentario con el marcador, que lista los sub-issues publicados.

Por eso la publicación es idempotente: si se corta a mitad de camino, el **Resume** la completa sin duplicar sub-issues ni dependencias. Para completarla hace falta el **Breakdown** local. Si falta y ya hay sub-issues publicados sin el comentario de publicación, el **Stage** frena y pide restaurar `tickets.json` (o volver a correr `/to-tickets <n>` con los mismos `id`). Si la publicación se cortó antes de crear el primer sub-issue y falta `tickets.json`, no queda rastro del **Breakdown**: el **Driver** corre el issue como **Direct Run**.

Con el comentario publicado, manda GitHub: el **Driver** no vuelve a crear tickets ni a marcar bloqueos, haga lo que se haga en GitHub o en `.factory/`. Un sub-issue editado queda como está, uno borrado no se vuelve a crear, una dependencia sacada no se vuelve a agregar, `tickets.json` cambiado (si sigue siendo válido) o borrado no cambia nada (uno inválido frena el preflight, ver [Breakdown](#breakdown)), y un sub-issue sin el marcador (porque se lo sacaron, o porque se sumó a mano) es un ticket más del **Run**.

## Frontera

Después de publicar, el **Driver** lee los tickets de GitHub: los sub-issues del issue, con sus etiquetas, su estado y sus `blockedBy`. Un ticket está hecho cuando la rama del **Run** en el remoto tiene su commit `Refs #<t>` con `Factory-Run: <n>`; un commit `Refs #<t>` de otro **Run** no cuenta.

Un ticket entra en la frontera cuando no está hecho, tiene `ready-for-agent` y está desbloqueado: cada issue de su `blockedBy` está hecho o cerrado en GitHub, sea un ticket del **Run** o un issue de afuera. De la frontera corre primero el que aparece antes en la lista de sub-issues del issue en GitHub: el orden de publicación, salvo que se reordenen.

Cuando ningún ticket puede correr y quedan tickets sin hacer, el **Run** frena sin review, con el PR en draft si ya existe (se abre con el primer ticket integrado), y el mensaje dice por qué espera cada uno: `needs-info`, sin `ready-for-agent` o bloqueado por qué issues. Con algún ticket en `needs-info`, la causa de la salida es `open_question`.

## Concurrencia

Corren hasta `concurrency.implementers` tickets a la vez (3 si la config no lo dice), cada uno en su rama local `factory/ticket-<t>` y su worktree `.factory/issue-<n>/worktrees/ticket-<t>`, creados desde la punta de la rama del **Run**. El **Implementer** de un ticket recibe el sub-issue como ticket y el issue como padre, con los **Attempts** de `attempts.implementation` y el **Gate** del ticket, igual que en un **Direct Run**.

La integración tiene un solo carril: los tickets se integran de a uno, en el orden en que terminan. Un ticket ocupa su lugar hasta que se integra, así que los **Attempts** del **Implementer** en su integración cuentan dentro de `concurrency.implementers`: nunca hay más **Implementers** en vuelo que ese límite.

Si un ticket devuelve `open_question`, el **Driver** comenta las preguntas en su sub-issue, le cambia `ready-for-agent` por `needs-info`, lo registra en el **Run Summary** y lo saltea junto con los que dependen de él; el resto sigue. Cualquier otro freno de un ticket (`blocked`, una falla `runtime` que frena sin reintentar, o **Attempts** agotados por `gate`, `conflict`, `schema`, `runtime`, timeout o efecto lateral) frena el **Run**: no arranca ningún ticket más, los que están corriendo terminan sus **Attempts** y se integran si quedan hechos, y el **Run** sale con todos los errores, el primero como causa. El worktree del ticket que frenó queda para auditar.

## Stage de integración

Con el ticket hecho y su **Gate** en verde, el **Driver**:

1. Commitea el worktree del ticket con `Refs #<t>`, `Factory-Run: <n>` y un `Behavior-Change:` por cada **Behavior Change**.
2. Mergea la punta de la rama del **Run** en la rama del ticket (`--no-ff`), salvo que la rama del ticket ya la tenga.
3. Si el merge no tiene conflictos, lo commitea (`Refs #<t>`, `Factory-Run: <n>`) y corre el **Gate** del ticket. En rojo, invoca al **Implementer** con la falla `gate`: el target, las últimas líneas del log, los SHAs de los dos lados y el **Report** de la implementación.
4. Si el merge tiene conflictos, lo deja a medias en el worktree e invoca al **Implementer** con la falla `conflict`: los archivos en conflicto, los SHAs de los dos lados y el **Report** de la implementación. El **Implementer** resuelve cada archivo y lo marca con `git add`, sin commitear. Un **Attempt** falla por `conflict` si queda una ruta sin resolver o un archivo con marcadores de conflicto, y por `side_effect` si aborta el merge; el siguiente **Attempt** arranca del merge recreado, con sus conflictos. Resuelto el merge, el **Driver** lo commitea con el resumen y los **Behavior Changes** del **Implementer** y corre el **Gate**.
5. Si el **Implementer** cambió algo más para dejar el **Gate** en verde, lo commitea aparte con `Refs #<t>` y `Factory-Run: <n>`.
6. Comprueba que la rama del ticket avanza por fast-forward desde la punta de la rama del **Run** y la pushea como la rama del **Run**, sin `--force`: el remoto solo la acepta como fast-forward.
7. Borra el worktree y la rama local del ticket, abre el PR en draft si todavía no existe (después del primer ticket integrado) y regenera su cuerpo.

Las correcciones de la integración tienen sus propios **Attempts** (`attempts.integration`). Si se agotan, el **Run** frena como con cualquier **Stage** agotado. Si el **Implementer** devuelve `open_question` en la integración, el ticket se saltea igual que en la implementación.

Con todos los tickets hechos, el **Run** sigue con el [Stage de review](#stage-de-review) y el [Stage de PR](#stage-de-pr) sobre la rama del **Run**, como un **Direct Run**: el commit del review lleva `Refs #<n>`, y en las correcciones el ticket del **Implementer** es el issue.

## Cuerpo del PR de un Run con Breakdown

Hasta que lo escribe el **PR Writer**, el **Driver** mantiene el cuerpo del PR en draft y lo regenera después de cada ticket integrado o salteado:

- una línea `Closes #<t>` por cada ticket hecho, y `Closes #<n>` solo cuando están hechos todos;
- una sección «Preguntas abiertas» con cada ticket en `needs-info` sin hacer y las últimas preguntas de su **Implementer**, según el **Run Summary**.

En el **Stage** de PR, el cuerpo final es el Summary, la Evidence y el Merge Danger del **PR Writer**, con el resultado del **Gate** final en la Evidence y una línea `Closes` por cada ticket y otra para el issue (ver [Stage de PR](#stage-de-pr)).

## Stage de implementación de un Direct Run

Después del preflight, el **Driver**:

1. Crea o actualiza el **Run Summary** en el issue.
2. Crea la rama `factory/issue-<n>` desde la base del preflight y su worktree en `.factory/issue-<n>/worktrees/run`.
3. Arma el **Brief** del **Implementer** con su prompt, plantilla y schema de [`roles/implementer/`](roles/implementer) (embebidos en el binario) y lo invoca por el runtime.
4. Valida el **Report** contra el schema por su cuenta. Si es `done`, corre el **Gate** del ticket en el worktree.
5. Con el **Gate** verde, commitea todo el worktree con `Refs #<n>`, el trailer `Factory-Run: <n>` y un `Behavior-Change:` por cada **Behavior Change** (un `done` sin diff queda como commit vacío), pushea la rama y abre el PR en draft con `Closes #<n>`.

Un **Report** fuera de schema, una falla del runtime, un `status` distinto de `done` o un **Gate** en rojo frenan el **Run** sin commitear.

### Falla `runtime`

Un runtime que termina sin devolver el **Report**, sin que haya vencido el timeout del **Role** ni se haya cancelado el **Run**, es un **Attempt** fallido con causa `runtime`, distinta de `schema`, que queda solo para un **Report** que no cumple el schema de su **Role**. Quien decide si reintentar es el adapter del runtime, no el **Driver**:

- Si otro **Attempt** puede devolver el **Report** (un corte transitorio de la API, por ejemplo), el **Driver** reintenta sin espera mientras le queden **Attempts** al **Stage**. Si se agotan, el **Run** sale con causa `runtime`.
- Si no, porque todos los **Attempts** repetirían la falla (un error de la config o del adapter), el **Run** frena en ese **Attempt**, sin gastar los que quedan, con causa `runtime` y un mensaje que lleva el error del runtime, apunta a la config del **Driver** y al adapter, y dice cómo retomar. En un **Run** con **Breakdown** es un freno de un ticket como cualquier otro.

Los tokens que el runtime informe junto con el error cuentan en el **Run Summary**.

Los commits salen con la identidad de git del checkout (`user.name` y `user.email`).

## Stage de review

Después de la implementación, con el PR en draft, el **Driver**:

1. Hace `git fetch` y calcula el punto fijo: el merge-base de la rama del **Run** con `origin/main`.
2. Invoca al **Reviewer** ([`roles/reviewer/`](roles/reviewer)) en el worktree del **Run**, con el punto fijo y el issue como spec. Sus **Findings** traen `axis` (`standards` o `spec`), `file`, `line` opcional, `summary` y `suggestion`, sin severidad. Un **Attempt** del **Reviewer** falla por `side_effect` si cambia `HEAD` o la rama, o si deja el worktree sucio; el siguiente arranca de un worktree recreado.
3. Si hay **Findings**, los publica en el PR (ver abajo) y después invoca al **Implementer** con todos ellos en la falla `findings`, con sus propios **Attempts** (`attempts.review`) y el **Gate** del ticket, que se agotan y frenan igual que en la implementación.
4. Commitea con `Refs #<n>`, `Factory-Run: <n>`, `Factory-Review: done` y un `Behavior-Change:` por cada **Behavior Change** de las correcciones (vacío si no hubo **Findings**) y pushea.

Hay una sola ronda: después de corregir no se vuelve a revisar. Si el **Implementer** de la ronda devuelve `open_question`, la pregunta va al issue, `ready-for-agent` pasa a `needs-info`, el PR queda en draft y no se commitea ninguna corrección de esa ronda.

### Los **Findings** en el PR

Apenas acepta el **Report** del **Reviewer**, y antes de invocar al **Implementer**, el **Driver** publica los **Findings** en un comentario del PR del **Run**, igual en un **Direct Run** que en un **Run** con **Breakdown**. Los publica el **Driver**, nunca el **Reviewer**, y solo si hay **Findings**: sin ellos no hay comentario, y un **Attempt** fallido del **Reviewer** no publica nada.

Es un comentario por cada **Resume** que hace review, con el marcador `<!-- factory:review-findings resume=<r> -->`: si un **Resume** repite el review, su comentario se suma al anterior, sin reemplazarlo. Tiene una lista numerada, separada por eje (un eje sin **Findings** no lleva título), con el archivo, la línea si la hay, el resumen y la sugerencia, y un estado para toda la lista, que el **Driver** actualiza en el mismo comentario:

- «corrección pendiente», al publicarlo;
- «corregidos en `<commit>`», con el resumen del **Implementer**, después del push;
- «sin corregir: el **Run** frenó por `<causa>`», con la misma causa que la salida del [**Run Summary**](#run-summary) (por ejemplo, `gate` (`make check`) en review), si el **Stage** de review frena después de publicarlo. El detalle del error queda en la terminal y en el [log](#log).

```markdown
<!-- factory:review-findings resume=0 -->
## Findings del Reviewer

Estado: corregidos en abc1234. <resumen del Implementer>

### Standards

1. `driver/pr.go:42`: <qué está mal>
   Sugerencia: <cómo corregirlo>

### Spec

2. `driver/pr_test.go`: <qué está mal>
   Sugerencia: <cómo corregirlo>
```

No hay estado por **Finding**: el **Report** del **Implementer** trae un resumen general. Publicar los **Findings** nunca es un **Gate**: si el comentario no se puede crear o actualizar, o supera los 65536 caracteres que acepta GitHub (no se corta ni se divide), el **Driver** deja un aviso en el [**Run Summary**](#run-summary) y el **Run** sigue igual. Si el proceso muere antes de actualizar el estado, el comentario queda en «corrección pendiente» y un **Resume** no lo repara: lo que dice si la corrección se hizo es el commit con `Factory-Review: done`.

## Stage de PR

Después del review, el **Driver**:

1. Invoca al **PR Writer** ([`roles/pr_writer/`](roles/pr_writer)) en el worktree del **Run**, con el issue, el punto fijo (para que lea el diff con `git diff`) y los trailers `Behavior-Change:` de los commits del **Run**, que el **Driver** lee de git. Su **Report** trae `title`, que el schema valida contra el formato Conventional Commits, y `summary`, `evidence` y `merge_danger` en markdown. Un **Attempt** del **PR Writer** falla por `side_effect` si cambia `HEAD` o la rama o si deja el worktree sucio, igual que el **Reviewer**. Sus **Attempts** son los de `attempts.pr`.
2. Corre el **Gate** del ticket una última vez (logs en `.factory/issue-<n>/pr/gate/`).
3. Pone el título y arma el cuerpo del PR con los títulos `## Summary`, `## Evidence` y `## Merge Danger`, cada uno una sola vez: si un texto del **PR Writer** empieza con su propio título, el **Driver** lo saca y conserva el resto, incluidos sus subtítulos. Al final de la Evidence, el **Driver** agrega el resultado del **Gate** final: con el **Gate** en verde, nombra cada target del `gate` de la config (`make check`, `make test-integration`); en rojo, dice que está en rojo y qué target falló, sin afirmar que esté en verde. El **PR Writer** no dice nada del **Gate**: su Evidence cuenta qué prueba el diff. Cierran el cuerpo las líneas `Closes` (`Closes #<n>` en un **Direct Run**; una por ticket y otra para el issue en un **Run** con **Breakdown**), que regenera el **Driver**.
4. Con el **Gate** final en rojo, el **Run** frena con el PR en draft. En verde, marca el PR listo para review, sin esperar a CI.
5. Borra el worktree.

## Resume

Volver a correr `make factory ISSUE=<n>` en cualquier punto es un **Resume**: el **Driver** no guarda estado propio, sino que recalcula el **Run** desde GitHub y git en cada arranque y saltea los **Stages** que ya dejaron su marca:

| **Stage** | Se saltea si |
| --- | --- |
| Implementación | la rama del **Run** en el remoto tiene un commit `Refs #<n>` con `Factory-Run: <n>` y sin `Factory-Review`. |
| Review | la rama tiene un commit `Refs #<n>` con `Factory-Run: <n>` y `Factory-Review: done`. |
| PR | el PR de la rama está listo para review. Sobre un PR ya listo, el **Driver** termina con exit code 0 sin hacer nada: no invoca agentes, no commitea ni publica. |

En un **Run** con **Breakdown**, además:

| **Stage** | Se saltea si |
| --- | --- |
| Publicación | el issue tiene el comentario `<!-- factory:breakdown-published -->`. Sin él, el **Resume** completa una publicación cortada: crea solo los tickets sin sub-issue con su marcador y agrega solo las dependencias que faltan. |
| Implementación e integración de un ticket | la rama del **Run** en el remoto tiene su commit `Refs #<t>` con `Factory-Run: <n>`: el ticket está hecho y no se vuelve a correr. |
| Ticket en `needs-info` | siempre, mientras no vuelva a tener `ready-for-agent`: no entra en la frontera, y los que dependen de él siguen bloqueados. |
| Review | la rama tiene el commit `Refs #<n>` con `Factory-Run: <n>` y `Factory-Review: done`. |

En cada arranque el worktree se recrea desde la rama del remoto (`origin/factory/issue-<n>`, o `origin/main` si la rama todavía no existe), y el de cada ticket desde la punta de esa rama: lo que quedó en el worktree de un **Run** frenado, incluidos commits locales sin pushear, se descarta. Un ticket que no llegó a integrarse vuelve a correr desde cero.

Cómo retomar según la causa del freno:

- Falla `runtime` que frena sin reintentar: corregí la config del **Driver** (`factory.json` en la raíz del repo cliente: ejecutable, modelo, effort) o el adapter según el error del runtime que trae el mensaje y volvé a correr el comando.
- **Gate** agotado, `blocked`, timeout, **Report** fuera de schema, `runtime` agotado, `conflict` agotado o efecto lateral prohibido: revisá el worktree y la auditoría que dejó el **Run**, destrabá la causa y volvé a correr el comando. Los tickets ya hechos no se repiten.
- `open_question` en un **Direct Run** o en las correcciones del review: contestá la pregunta en el issue, cambiá `needs-info` por `ready-for-agent` y volvé a correr el comando.
- Tickets en `needs-info`: contestá las preguntas comentadas en cada sub-issue (si ya hay PR en draft, también están en su sección «Preguntas abiertas»), volveles a poner `ready-for-agent` y volvé a correr el comando. El **Run** retoma desde los tickets que faltan.
- Ticket sin `ready-for-agent` o bloqueado por un issue de afuera del **Run**: poné la etiqueta o cerrá el bloqueante y volvé a correr el comando.
- Publicación cortada: volvé a correr el comando desde el mismo checkout, con `tickets.json` en su lugar. Si lo borraste, restauralo o volvé a correr `/to-tickets <n>` con los mismos `id`: sin él, el **Driver** frena si ya hay sub-issues publicados, y si no llegó a crear ninguno corre el issue como **Direct Run**.

Un **Resume** funciona igual con `.factory/` borrada, salvo una publicación cortada, que necesita `tickets.json`: fuera de eso, el **Driver** nunca la lee para decidir.

## Run Summary

Un único comentario en el issue, con el marcador `<!-- factory:run-summary -->`, un bloque legible y un JSON embebido. Registra el modo (**Direct Run** o **Breakdown**, con los tickets publicados), cada **Attempt** con su número de **Resume** (0 en la primera invocación, el de su carpeta `attempts/resume-<r>/`), su resultado y su causa (y su ticket, en los **Attempts** de implementación e integración de un **Run** con **Breakdown**), las preguntas abiertas del **Implementer** de cada ticket, los **Findings** por eje, las rondas de corrección, cada **Finding** del **Reviewer** en el campo `review_findings` del JSON (con `resume`, `axis`, `file`, `line` si la hay y `summary`; la sugerencia va solo en el [comentario del PR](#los-findings-en-el-pr)), los tokens de entrada y de salida por **Role**, con el modelo y el runtime, la cantidad de **Resumes**, cada salida con su **Stage** y su causa (`pr_ready`, `blocked`, `open_question`, `runtime` cuando una falla del runtime frena sin reintentar, la causa del último **Attempt** de un **Stage** agotado o `error`), con el target que falló cuando la causa es `gate`, y el tiempo de reloj desde el primer arranque hasta el PR listo (`null` hasta entonces).

Se acumula entre **Resumes**: el **Driver** lee el comentario anterior solo para sumarle la medición, nunca para decidir un **Stage**. Si no lo puede leer, avisa y la medición arranca de cero, salvo el número de **Resume**, que sigue al de las carpetas de `attempts/`. Un **Run Summary** de un **Driver** anterior, sin el número de **Resume** de cada **Attempt**, se lee igual y esos **Attempts** quedan con 0; uno sin `review_findings` se lee, sin avisos, como una lista vacía. Si el runtime no informa los tokens, quedan en `null` con un aviso que dice el **Attempt** y su **Resume**. Si el comentario no se puede publicar, el **Driver** avisa y el **Run** sigue: la medición nunca es un **Gate**. Cada aviso del **Run Summary** sale además en el [log](#log) con nivel `WARN`.

## `FACTORY_RUNTIME`

Elige el runtime de los **Atomic Agents**. Hoy el único válido es `claude`, que también es el valor por defecto: cualquier otro valor frena el preflight. El preflight comprueba que el ejecutable que la config declara para ese runtime exista.

### `claude`

Cada **Attempt** es una invocación headless de `claude -p` (adapter [`claudecli`](claudecli)) en el worktree del **Run**, o en el del ticket para la implementación y la integración de un ticket de un **Run** con **Breakdown**:

- El **Brief** entero, con el prompt del **Role**, va por la entrada estándar.
- El modelo y el effort del **Role** salen de la config (`--model`, `--effort`), y el schema del **Report** va en `--json-schema`.
- La salida es un evento JSON por línea (`--output-format stream-json --verbose`): mensajes, tool calls y sus resultados. Cada línea va al [transcript del **Attempt**](#seguir-un-attempt-en-vivo) a medida que llega. El evento `"type": "result"` trae el **Report**, los tokens y el error; no siempre es la última línea (después pueden llegar eventos `system`) y, si llega más de uno, vale el último. El **Report** es su `structured_output`, o su `result` si no lo trae; el **Driver** lo valida contra el schema por su cuenta.
- Los tokens salen de `modelUsage` del último evento `result`, que trae lo que consumió toda la invocación, por modelo y con los subagentes incluidos. Los de entrada suman, sobre todos los modelos, `inputTokens`, `cacheCreationInputTokens` y `cacheReadInputTokens`; los de salida suman `outputTokens`. Los eventos `result` anteriores no se suman: el último ya trae el acumulado. Si `modelUsage` falta o está vacío, salen de `usage`, que no incluye a los subagentes (los de entrada suman los no cacheados, los de creación de caché y los leídos de caché), y si tampoco hay `usage` quedan en `null`. El total se anota bajo el modelo configurado del **Role**, aunque un subagente haya usado otro modelo. Antes los tokens salían siempre de `usage`, así que las cifras de **Runs** anteriores cuentan de menos los **Attempts** con subagentes y no son comparables con las nuevas.
- Un exit code distinto de cero, una salida sin evento `result` o un evento `result` con `is_error` son una [falla `runtime`](#falla-runtime), distinta de un **Report** fuera de schema. El adapter lee la salida aunque el exit code sea distinto de cero y decide si reintentar:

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
- Permisos, como defensa extra (el control es el **Gate** de efectos laterales): nadie pregunta (`--permission-prompts none`); todos los **Roles** pueden usar skills, subagentes, `make` y `git status`, `diff`, `log`, `show` y `merge-base`, y tienen prohibidos commit, checkout, switch, reset, stash, merge, rebase, push y `gh`. El **Implementer** además edita archivos (`acceptEdits`). El **Reviewer** y el **PR Writer** no editan (`dontAsk`, sin `Edit` ni `Write`).
- La sesión no se guarda (`--no-session-persistence`): el registro de lo que hizo el **Atomic Agent** es el transcript del **Attempt**.

### Seguir un Attempt en vivo

Cada **Attempt** escribe sus eventos (mensajes, tool calls y sus resultados) en `events.jsonl`, en su carpeta de [`.factory/`](#factory), a medida que ocurren. El **Driver** le pasa el destino al runtime: solo él conoce las carpetas de `.factory/`. Para seguir el **Attempt** que corre:

```sh
tail -f .factory/issue-<n>/attempts/resume-<r>/<attempt>/events.jsonl | jq .
```

Lo escrito queda en el archivo aunque el **Attempt** falle, se corte por timeout o termine sin evento `result`, así que sirve también para auditarlo después. Si el transcript no se puede crear o escribir, el **Driver** avisa en el **Run Summary** y el **Attempt** da el mismo resultado: el transcript nunca es un **Gate**. Solo el runtime `claude` escribe eventos.

Decisión acordada (#105): el aviso de un transcript que falla va como warning del **Run Summary**, una vez por **Attempt** y al terminar ese **Attempt**; no hay aviso en vivo. Desde el #110 ese warning sale además en el [log](#log), también al terminar el **Attempt**. Quien sigue un **Attempt** en vivo nota la falla porque `events.jsonl` deja de crecer, o no existe; desde la primera escritura que falla, el **Driver** descarta el resto de los eventos de ese **Attempt**.

## Config

La config del **Driver** es del repo cliente: va versionada en `factory.json`, en su raíz. `make factory` se la pasa con `-config`, y sin ese flag el **Driver** busca `factory.json` en el directorio en el que corre. El **Driver** la carga y valida al arrancar, y una config inválida frena el **Run** con un mensaje que nombra el campo.

La factory trae [`config.example.json`](config.example.json) como punto de partida para un cliente nuevo. Es la config que validan los tests de la factory, que nunca leen la de un cliente.

| Campo | Qué declara |
| --- | --- |
| `github.executable`, `github.repo` | El ejecutable de `gh` y el repo (`owner/name`) del adapter real de GitHub. |
| `runtimes.<runtime>.executable` | El ejecutable de cada runtime. Una ruta sin `/` se busca en el `PATH`. Los tests apuntan acá a un `claude` falso. |
| `roles.<role>.<runtime>` | `model`, `effort` y `timeout` (duración de Go, como `45m`) de cada **Role** (`implementer`, `reviewer`, `pr_writer`) en cada runtime declarado. |
| `concurrency.implementers` | Cuántos tickets de un **Breakdown** corren a la vez, contando las correcciones de su integración. Al menos 1; si falta, son 3. La integración tiene un solo carril. |
| `attempts.<stage>` | **Attempts** de cada **Stage** (`implementation`, `integration`, `review`, `pr`). Si falta, son 2. Al menos 1. Los de `integration` son los del **Implementer** de un ticket para resolver los conflictos del merge de la rama del **Run** o dejar su **Gate** en verde después del merge. |
| `gate.targets` | Los targets de `make` que forman el **Gate** del ticket. La factory solo mira sus exit codes. |
| `gate.failure_log_lines` | Cuántas líneas del final del log de un target en rojo viajan en la falla. |

## `.factory/`

Carpeta local, ignorada por git, para auditoría. `tickets.json` es la única entrada que el **Driver** lee de ahí: junto con los sub-issues del issue, decide si corre con **Breakdown** y, mientras la publicación no termine, qué tickets publicar. Todo lo demás lo escribe el **Driver** y nunca lo lee para decidir. Fuera de una publicación cortada, se puede borrar en cualquier momento sin cambiar el resultado de un **Resume**.

Cada invocación del **Driver** escribe su auditoría en carpetas propias: ninguna pisa la de otra. La excepción es `driver.log`, el [log](#log) del issue, al que cada invocación agrega sus líneas al final sin borrar las anteriores.

- Los **Attempts**, el **Gate** después del merge y el **Gate** final van a `attempts/resume-<r>/`, donde `<r>` es el número de **Resume** de la invocación. El número es el siguiente a la cantidad de **Resumes** del **Run Summary** anterior, o 0 si no hay uno; si esa carpeta ya existe (por ejemplo, porque el **Run Summary** anterior no se pudo leer), el **Driver** toma el primer número siguiente cuya carpeta no exista. El **Run Summary** registra ese número en cada **Attempt**. La numeración de los **Attempts** vuelve a 1 en cada **Resume**: la carpeta es lo que separa los de cada invocación.
- El preflight corre antes de leer el **Run Summary**, así que no sabe su número de **Resume**: sus logs van a `preflight/<k>/`, con `<k>` el primer número desde 1 cuya carpeta no exista. Cuenta todos los arranques, también los que frenan en el preflight, así que no coincide con el número de **Resume**.

Para elegir la carpeta, el **Driver** solo mira qué carpetas existen, nunca lo que tienen.

```
.factory/issue-<n>/
├── tickets.json                    # el Breakdown local que escribe /to-tickets
├── driver.log                      # el log del Driver, acumulado entre arranques
├── preflight/<k>/<target>.log      # el Gate sobre la base de cada arranque (1 el primero)
├── worktrees/
│   ├── run/                        # el worktree del Run (se borra con el PR listo)
│   └── ticket-<t>/                 # el worktree de cada ticket (se borra al integrarlo)
└── attempts/
    └── resume-<r>/                     # los Attempts de la invocación del Resume <r> (0 la primera)
        ├── implementation-<k>/         # cada Attempt del Implementer de un Direct Run
        │   ├── brief.md                # el Brief del Attempt
        │   ├── events.jsonl            # el transcript en vivo del Attempt
        │   ├── report.json             # el Report crudo
        │   ├── tokens.json             # los tokens, o null
        │   └── gate/<target>.log       # el Gate del ticket
        ├── ticket-<t>-<k>/             # cada Attempt del Implementer del ticket <t>
        ├── ticket-<t>-merge/gate/      # el Gate del ticket <t> después del merge sin conflictos
        ├── ticket-<t>-integration-<k>/ # cada Attempt de la integración del ticket <t>
        ├── review-reviewer-<k>/        # cada Attempt del Reviewer (sin Gate)
        ├── review-implementer-<k>/     # cada Attempt de la ronda de correcciones
        ├── pr-pr_writer-<k>/           # cada Attempt del PR Writer (sin Gate)
        └── pr/gate/<target>.log        # el Gate final
```
