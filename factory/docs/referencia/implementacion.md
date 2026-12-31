# Stage de implementación de un Direct Run

Después del preflight, el **Driver**:

1. Crea o actualiza el **Run Summary** en el issue.
2. Crea la rama `factory/issue-<n>` desde la base del preflight y su worktree en `.factory/issue-<n>/worktrees/run`.
3. Arma el **Brief** del **Implementer** con su prompt, plantilla y schema de [`roles/implementer/`](../../roles/implementer) (embebidos en el binario) y lo invoca por el runtime. El **Brief** nombra la [**Autonomy Policy**](#la-autonomy-policy) en su propia sección.
4. Valida el **Report** contra el schema por su cuenta. Si es `done`, corre el **Gate** del ticket en el worktree.
5. Con el **Gate** verde, commitea todo el worktree con `Refs #<n>`, el trailer `Factory-Run: <n>`, un `Behavior-Change:` por cada **Behavior Change** y el registro de las [**Autonomous Decisions**](#las-autonomous-decisions) (un `done` sin diff queda como commit vacío), pushea la rama y abre el PR en draft con `Closes #<n>`.

Un **Report** fuera de schema, una falla del runtime, un `status` distinto de `done` o un **Gate** en rojo frenan el **Run** sin commitear.

## Las Autonomous Decisions

El **Report** del **Implementer** trae `autonomous_decisions`, una lista obligatoria, vacía si no hubo: cada decisión que tomó sin preguntar porque la **Autonomy Policy** lo deja, con sus cuatro datos obligatorios (`decision`, qué había que decidir; `chosen`, qué eligió; `discarded`, qué descartó; y `reason`, por qué). Si la decisión cambia algo que quien usa el código nota, también va en `behavior_changes`. Una decisión que cambia otra es una entrada nueva que dice cuál reemplaza: se muestran las dos.

El **Driver** las guarda en el **Run Ledger**, en el mismo commit que el trabajo del **Implementer**:

- `Autonomous-Decision-Count: <k>`, la cantidad, en todo commit del **Driver**, aunque sea 0. Un commit del **Driver** sin este trailer es de un **Driver** anterior, que no registraba las decisiones.
- Un `Autonomous-Decision:` por decisión, en una línea: un objeto JSON con los cuatro datos y el **Stage** del que salió (`implementation`, `integration` o `review`). Los cuatro datos vuelven por separado, tal como se escribieron salvo los saltos de línea, que pasan a ser un espacio: comillas, dos puntos o `-->` no los cortan.

Solo se registra el **Report** aceptado, una vez. El **Attempt** siguiente a uno fallido recibe el **Report** anterior y vuelve a declarar las decisiones que siguen en el worktree: las del fallido no se guardan. En la integración, el merge que resuelve el **Implementer** se commitea sin decisiones, porque su **Attempt** todavía no está aceptado si el **Gate** da rojo; las del **Report** aceptado van en el commit siguiente, que es un commit vacío si no cambió nada después del merge. Un freno por `open_question` no registra decisiones.

El PR las muestra en su propia sección ([Stage de PR](pr.md#stage-de-pr)).

## La Autonomy Policy

El **Brief** del **Implementer**, en la implementación, en la integración y en la corrección de los **Findings**, tiene una sección «Autonomy Policy» con la ruta del `AUTONOMY.md` de la raíz del cliente ([Contrato del cliente](contrato-del-cliente.md)). Va como ruta, igual que los context pointers: el **Brief** no copia el archivo. El del **Reviewer** también la trae ([Review](review.md)); el del **PR Writer** no. Por qué es así está en el [ADR «La Autonomy Policy»](../adr/0008-autonomy-policy.md).

El prompt del **Implementer** manda a la política para lo que el spec no fija: qué decide solo y qué pregunta, como un seam de test nuevo o apartarse de un detalle técnico del spec. Si otro context pointer también dice cuándo preguntar, gana la regla más estricta, y antes de frenar con `open_question` junta todas las preguntas en un solo **Report**.

Cada pregunta de `open_questions` trae, además de `question` y `context`, dos datos obligatorios: `recommendation`, lo que recomienda, para que un «sí» la conteste (si ninguna opción lo convence, elige una igual y lo dice), y `reason`, por qué pregunta: `doubt`, una duda; `ask_always`, una regla de «Preguntar siempre» de la política; o `contradiction`, dos comportamientos que se contradicen. Una pregunta sin alguno de los dos, o con otro motivo, hace fallar el **Attempt** por `schema`. El **Driver** publica los dos en el comentario con las preguntas y los guarda en el [**Run Summary**](auditoria.md#run-summary), en un **Direct Run** y en un **Breakdown**.

La política no afloja las reglas fijas del prompt: los efectos laterales prohibidos y no elegir entre dos comportamientos que se contradicen, que es siempre un `open_question`.

Un **Run** no cambia su propia política. El **Driver** lee el `AUTONOMY.md` de la raíz del worktree antes y después de cada **Attempt**, de cualquier **Role**. Si cambió, se borró o se movió, el **Attempt** falla por `side_effect` y el siguiente arranca de un worktree recreado, con el archivo original. Compara el worktree antes y después del **Attempt**, no contra la base, así que no falla un archivo del mismo nombre en otra carpeta, ni un **Resume** cuya rama trajo un `AUTONOMY.md` distinto desde la base. Vale solo para la raíz del cliente: el template de la factory se puede editar.

## Falla `runtime`

Un runtime que termina sin devolver el **Report**, sin que haya vencido el timeout del **Role** ni se haya cancelado el **Run**, es un **Attempt** fallido con causa `runtime`, distinta de `schema`, que queda solo para un **Report** que no cumple el schema de su **Role**. Quien decide si reintentar es el adapter del runtime, no el **Driver**:

- Si otro **Attempt** puede devolver el **Report** (un corte transitorio de la API, por ejemplo), el **Driver** reintenta sin espera mientras le queden **Attempts** al **Stage**. Si se agotan, el **Run** sale con causa `runtime`.
- Si no, porque todos los **Attempts** repetirían la falla (un error de la config o del adapter), el **Run** frena en ese **Attempt**, sin gastar los que quedan, con causa `runtime` y un mensaje que lleva el error del runtime, apunta a la config del **Driver** y al adapter, y dice cómo retomar. En un **Run** con **Breakdown** es un freno de un ticket como cualquier otro.

Los tokens que el runtime informe junto con el error cuentan en el **Run Summary**.

Los commits salen con la identidad de git del checkout (`user.name` y `user.email`).

# Breakdown

Un **Breakdown** arranca local: `/to-tickets <n>` no publica nada, sino que escribe el **Breakdown** aprobado en `.factory/issue-<n>/tickets.json`. El **Driver** lo lee de `.factory/` del checkout desde el que corre `make factory`, así que `/to-tickets` tiene que correr en ese mismo checkout: un `tickets.json` escrito en otro worktree no existe para el **Driver**, que correría el issue como **Direct Run**.

El archivo cumple [`driver/tickets.schema.json`](../../driver/tickets.schema.json), que va embebido en el binario: un objeto con `tickets`, una lista no vacía de tickets, cada uno con exactamente estos campos:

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

# Stage de publicación

Es el primer **Stage** de un **Run** con **Breakdown**, sin **Attempts**. Mientras el issue no tenga el comentario con el marcador `<!-- factory:breakdown-published -->`, el **Driver**:

1. Crea, en el orden del archivo, cada ticket de `tickets.json` que todavía no tiene su sub-issue, con `ready-for-agent` y el marcador `<!-- factory:ticket <n>/<id> -->` al final del cuerpo. El marcador es lo que lo identifica: un ticket que ya tiene un sub-issue con su marcador no se vuelve a crear.
2. Marca cada `blocked_by` como dependencia nativa de GitHub (el sub-issue queda bloqueado por el de su bloqueante), salvo las que ya existen.
3. Deja en el issue el comentario con el marcador, que lista los sub-issues publicados.

Por eso la publicación es idempotente: si se corta a mitad de camino, el **Resume** la completa sin duplicar sub-issues ni dependencias. Para completarla hace falta el **Breakdown** local. Si falta y ya hay sub-issues publicados sin el comentario de publicación, el **Stage** frena y pide restaurar `tickets.json` (o volver a correr `/to-tickets <n>` con los mismos `id`). Si la publicación se cortó antes de crear el primer sub-issue y falta `tickets.json`, no queda rastro del **Breakdown**: el **Driver** corre el issue como **Direct Run**.

Con el comentario publicado, manda GitHub: el **Driver** no vuelve a crear tickets ni a marcar bloqueos, haga lo que se haga en GitHub o en `.factory/`. Un sub-issue editado queda como está, uno borrado no se vuelve a crear, una dependencia sacada no se vuelve a agregar, `tickets.json` cambiado (si sigue siendo válido) o borrado no cambia nada (uno inválido frena el preflight, ver [Breakdown](#breakdown)), y un sub-issue sin el marcador (porque se lo sacaron, o porque se sumó a mano) es un ticket más del **Run**.

# Frontera

Después de publicar, el **Driver** lee los tickets de GitHub: los sub-issues del issue, con sus etiquetas, su estado y sus `blockedBy`. Un ticket está hecho cuando la rama del **Run** en el remoto tiene su commit `Refs #<t>` con `Factory-Run: <n>`; un commit `Refs #<t>` de otro **Run** no cuenta.

Un ticket entra en la frontera cuando no está hecho, tiene `ready-for-agent` y está desbloqueado: cada issue de su `blockedBy` está hecho o cerrado en GitHub, sea un ticket del **Run** o un issue de afuera. De la frontera corre primero el que aparece antes en la lista de sub-issues del issue en GitHub: el orden de publicación, salvo que se reordenen.

Cuando ningún ticket puede correr y quedan tickets sin hacer, el **Run** frena sin review, con el PR en draft si ya existe (se abre con el primer ticket integrado), y el mensaje dice por qué espera cada uno: `needs-info`, sin `ready-for-agent` o bloqueado por qué issues. Con algún ticket en `needs-info`, la causa de la salida es `open_question`.

# Concurrencia

Corren hasta `concurrency.implementers` tickets a la vez (3 si la config no lo dice), cada uno en su rama local `factory/ticket-<t>` y su worktree `.factory/issue-<n>/worktrees/ticket-<t>`, creados desde la punta de la rama del **Run**. El **Implementer** de un ticket recibe el sub-issue como ticket y el issue como padre, con los **Attempts** de `attempts.implementation` y el **Gate** del ticket, igual que en un **Direct Run**.

La integración tiene un solo carril: los tickets se integran de a uno, en el orden en que terminan. Un ticket ocupa su lugar hasta que se integra, así que los **Attempts** del **Implementer** en su integración cuentan dentro de `concurrency.implementers`: nunca hay más **Implementers** en vuelo que ese límite.

Si un ticket devuelve `open_question`, el **Driver** comenta las preguntas en su sub-issue, le cambia `ready-for-agent` por `needs-info`, lo registra en el **Run Summary** y lo saltea junto con los que dependen de él; el resto sigue. Cualquier otro freno de un ticket (`blocked`, una falla `runtime` que frena sin reintentar, o **Attempts** agotados por `gate`, `conflict`, `schema`, `runtime`, timeout o efecto lateral) frena el **Run**: no arranca ningún ticket más, los que están corriendo terminan sus **Attempts** y se integran si quedan hechos, y el **Run** sale con todos los errores, el primero como causa. El worktree del ticket que frenó queda para auditar.

# Stage de integración

Con el ticket hecho y su **Gate** en verde, el **Driver**:

1. Commitea el worktree del ticket con `Refs #<t>`, `Factory-Run: <n>`, un `Behavior-Change:` por cada **Behavior Change** y el registro de las [**Autonomous Decisions**](#las-autonomous-decisions).
2. Mergea la punta de la rama del **Run** en la rama del ticket (`--no-ff`), salvo que la rama del ticket ya la tenga.
3. Si el merge no tiene conflictos, lo commitea (`Refs #<t>`, `Factory-Run: <n>`) y corre el **Gate** del ticket. En rojo, invoca al **Implementer** con la falla `gate`: `make factory-gate`, las últimas líneas del log, los SHAs de los dos lados y el **Report** de la implementación.
4. Si el merge tiene conflictos, lo deja a medias en el worktree e invoca al **Implementer** con la falla `conflict`: los archivos en conflicto, los SHAs de los dos lados y el **Report** de la implementación. El **Implementer** resuelve cada archivo y lo marca con `git add`, sin commitear. Un **Attempt** falla por `conflict` si queda una ruta sin resolver o un archivo con marcadores de conflicto, y por `side_effect` si aborta el merge; el siguiente **Attempt** arranca del merge recreado, con sus conflictos. Resuelto el merge, el **Driver** lo commitea con el resumen y los **Behavior Changes** del **Implementer**, sin sus decisiones, y corre el **Gate**.
5. Si el **Implementer** cambió algo más para dejar el **Gate** en verde, lo commitea aparte con `Refs #<t>`, `Factory-Run: <n>` y las **Autonomous Decisions** del **Report** aceptado. Si no cambió nada más pero declaró decisiones, las guarda en un commit vacío.
6. Comprueba que la rama del ticket avanza por fast-forward desde la punta de la rama del **Run** y la pushea como la rama del **Run**, sin `--force`: el remoto solo la acepta como fast-forward.
7. Borra el worktree y la rama local del ticket, abre el PR en draft si todavía no existe (después del primer ticket integrado) y regenera su cuerpo.

Las correcciones de la integración tienen sus propios **Attempts** (`attempts.integration`). Si se agotan, el **Run** frena como con cualquier **Stage** agotado. Si el **Implementer** devuelve `open_question` en la integración, el ticket se saltea igual que en la implementación.

Con todos los tickets hechos, el **Run** sigue con el [Stage de review](review.md#stage-de-review) y el [Stage de PR](pr.md#stage-de-pr) sobre la rama del **Run**, como un **Direct Run**: el commit del review lleva `Refs #<n>`, y en las correcciones el ticket del **Implementer** es el issue.

# Cuerpo del PR de un Run con Breakdown

Hasta que lo escribe el **PR Writer**, el **Driver** mantiene el cuerpo del PR en draft y lo regenera después de cada ticket integrado o salteado:

- una línea `Closes #<t>` por cada ticket hecho, y `Closes #<n>` solo cuando están hechos todos;
- una sección «Preguntas abiertas» que lista cada ticket en `needs-info` sin hacer (`- #<t>`): la pregunta está en el sub-issue, que GitHub enlaza.

En el **Stage** de PR, el cuerpo final es el Summary, la Evidence y el Merge Danger del **PR Writer**, con el resultado del **Gate** final en la Evidence y una línea `Closes` por cada ticket y otra para el issue (ver [Stage de PR](pr.md#stage-de-pr)).
