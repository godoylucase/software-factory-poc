# Resume

Volver a correr `make factory ISSUE=<n>` en cualquier punto es un **Resume**: el **Driver** no guarda estado propio, sino que recalcula el **Run** desde GitHub y desde el **Run Ledger** en cada arranque y saltea los **Stages** que ya dejaron su marca. El **Run Ledger** son los commits del **Driver** en la rama del **Run** en el remoto, desde la rama base: los de asunto `Refs #<x>` con `Factory-Run: <n>`. Un commit sin `Factory-Run: <n>`, como uno humano o uno de otro **Run**, no cuenta, y tampoco sus `Behavior-Change:` ni sus `Autonomous-Decision:`.

Un **Resume** conserva las [**Autonomous Decisions**](implementacion.md#las-autonomous-decisions) ya registradas: viven en los commits del **Run Ledger**, así que el PR que termina el **Run** muestra las de todas sus invocaciones. Si la rama tiene commits de un **Driver** anterior, que no las registraba, el PR lo dice.

| **Stage** | Se saltea si |
| --- | --- |
| Implementación | el **Run Ledger** tiene un commit `Refs #<n>` sin `Factory-Review`. |
| Review | el **Run Ledger** tiene un commit `Refs #<n>` con `Factory-Review: done`. Sin él, si el PR tiene los **Findings** de un review sin terminar sobre el mismo `HEAD`, se saltea solo el **Reviewer**: el **Resume** [corrige esos **Findings**](review.md#un-resume-que-retoma-el-review). |
| PR | el PR de la rama está listo para review. Sobre un PR ya listo, el **Driver** termina con exit code 0 sin hacer nada: no invoca agentes, no commitea ni publica. |

En un **Run** con **Breakdown**, además:

| **Stage** | Se saltea si |
| --- | --- |
| Publicación | el issue tiene el comentario `<!-- factory:breakdown-published -->`. Sin él, el **Resume** completa una publicación cortada: crea solo los tickets sin sub-issue con su marcador y agrega solo las dependencias que faltan. |
| Implementación e integración de un ticket | el **Run Ledger** tiene algún commit `Refs #<t>`: el ticket está hecho y no se vuelve a correr. |
| Ticket en `needs-info` | siempre, mientras no vuelva a tener `ready-for-agent`: no entra en la frontera, y los que dependen de él siguen bloqueados. |
| Review | el **Run Ledger** tiene el commit `Refs #<n>` con `Factory-Review: done`. Sin él, el **Reviewer** se saltea igual que en un **Direct Run** si el PR tiene los **Findings** de un review sin terminar sobre el mismo `HEAD`. |

En cada arranque el worktree se recrea desde la rama del remoto (`origin/factory/issue-<n>`, o `origin/<base>` si la rama todavía no existe), y el de cada ticket desde la punta de esa rama: lo que quedó en el worktree de un **Run** frenado, incluidos commits locales sin pushear, se descarta. Un ticket que no llegó a integrarse vuelve a correr desde cero.

Cómo retomar según la causa del freno:

- Falla `runtime` que frena sin reintentar: corregí la config del **Driver** (`factory.json` en la raíz del repo cliente: ejecutable, modelo, effort) o el adapter según el error del runtime que trae el mensaje y volvé a correr el comando.
- **Gate** agotado, `blocked`, timeout, **Report** fuera de schema, `runtime` agotado, `conflict` agotado o efecto lateral prohibido: revisá el worktree y la auditoría que dejó el **Run**, destrabá la causa y volvé a correr el comando. Los tickets ya hechos no se repiten.
- `open_question` en un **Direct Run** o en las correcciones del review: contestá la pregunta con un comentario en el issue, cambiá `needs-info` por `ready-for-agent` y volvé a correr el comando. La respuesta llega al [**Brief**](#preguntas-y-respuestas). Tras un freno en las correcciones, el **Resume** corrige los **Findings** ya publicados en el PR sin volver a invocar al **Reviewer**, salvo que hayas subido un commit a la rama, y el comentario de esos **Findings** termina diciendo qué se hizo con cada uno.
- Tickets en `needs-info`: contestá con un comentario las preguntas de cada sub-issue (si ya hay PR en draft, su sección «Preguntas abiertas» lista esos tickets), volveles a poner `ready-for-agent` y volvé a correr el comando. Cada respuesta va en el mismo sub-issue que la pregunta, y llega al [**Brief**](#preguntas-y-respuestas). El **Run** retoma desde los tickets que faltan.
- Ticket sin `ready-for-agent` o bloqueado por un issue de afuera del **Run**: poné la etiqueta o cerrá el bloqueante y volvé a correr el comando.
- Preflight frenado porque el issue del **Run** está bloqueado por un issue abierto: cerrá cada bloqueante que lista el mensaje, o sacá la dependencia en GitHub, y volvé a correr el comando. El chequeo es el mismo en cada arranque, sin caso especial para un **Resume**.
- Preflight frenado porque la base no cumple el [Contrato del cliente](contrato-del-cliente.md#contrato-del-cliente): corré `make factory-doctor`, arreglá lo que falte, llevalo a la base y volvé a correr el comando.
- **Run** interrumpido, porque el **Driver** murió sin llegar a salir: volvé a correr el comando en el worktree que muestra el **Dashboard**.
- PR listo para review: no hay nada que retomar; revisá el PR en GitHub y mergealo.
- Publicación cortada: volvé a correr el comando desde el mismo checkout, con `tickets.json` en su lugar. Si lo borraste, restauralo o volvé a correr `/to-tickets <n>` con los mismos `id`: sin él, el **Driver** frena si ya hay sub-issues publicados, y si no llegó a crear ninguno corre el issue como **Direct Run**.

**De quién son las marcas.** Un comentario del **Driver**, como el de la publicación del **Breakdown**, los **Findings** del PR o el [**Run Summary**](auditoria.md#run-summary), cuenta solo si su autor tiene permisos en el repo (`OWNER`, `MEMBER` o `COLLABORATOR`, el mismo filtro de las [respuestas](#preguntas-y-respuestas)) y si empieza con su marcador, sin contar espacios: nombrarlo en el medio no cuenta. Uno que no cuenta es como si no existiera, sin aviso en el log: el **Driver** sigue buscando en los siguientes y, si no hay otro, publica el suyo, sin editar nunca el ajeno. En un repo público cualquiera puede escribir un marcador, y así un tercero no saltea al **Reviewer** ni da por publicado un **Breakdown**. Lo mismo valen el [**Dashboard**](dashboard-detalle.md) y las [estadísticas](estadisticas.md).

**De quién es el PR.** El PR del **Run** es el de la rama `factory/issue-<n>` del propio repo: un PR abierto desde un fork no cuenta, aunque su rama se llame igual. El **Driver** toma el más reciente de los abiertos que no vienen de un fork; si solo hay PRs de forks, abre el suyo, sin tocar nunca el ajeno. Así un tercero no termina un **Run** con un PR suyo listo para review ni hace que el **Driver** le escriba el título y el cuerpo a uno en draft. El [**Dashboard**](dashboard.md) y las [estadísticas](estadisticas.md) aplican el mismo filtro.

Un **Resume** funciona igual con `.factory/` borrada, salvo una publicación cortada, que necesita `tickets.json`: fuera de eso, el **Driver** nunca la lee para decidir.

## Preguntas y respuestas

Una `open_question` se contesta con un comentario en el issue donde quedó la pregunta: el del **Run**, o el sub-issue del ticket. No hace falta editar el cuerpo. Cada pregunta del comentario trae su contexto, la recomendación del **Implementer** y por qué pregunta (duda, «Preguntar siempre» de la **Autonomy Policy** o contradicción): un «sí» acepta la recomendación. Las mismas preguntas quedan en el [**Run Summary**](auditoria.md#run-summary). El **Brief** lleva las preguntas y las respuestas en una sección «Preguntas y respuestas», que solo aparece si hay alguna y que dice que una respuesta completa el spec y prevalece si contradice el cuerpo.

**Qué comentarios entran.** El comentario del **Driver** con las preguntas empieza con el marcador `<!-- factory:open-question -->`. Desde el primero con ese marcador entran, en orden, todas las preguntas y todo comentario posterior que no empiece con un marcador de la factory. Lo comentado antes de la primera pregunta no entra, y el [**Run Summary**](auditoria.md#run-summary) tampoco. Las preguntas que publicó un **Driver** anterior, sin el marcador, no se reconocen.

**De quién.** Solo los de un autor con permisos en el repo: los que GitHub informa como `OWNER`, `MEMBER` o `COLLABORATOR`. Cualquier otro comentario posterior a la primera pregunta se omite, con un aviso `WARN` en el [log](uso.md#log) que nombra a su autor.

**Qué recibe cada Role:**

| Quién | Qué recibe |
| --- | --- |
| Los tres **Roles** en un **Direct Run** | Lo del issue. |
| El **Implementer** de un ticket, en su implementación y en su integración | Lo del ticket y lo del issue padre, nunca lo de otro ticket. |
| El **Reviewer**, el **PR Writer** y el **Implementer** de las correcciones del review, con **Breakdown** | Lo del issue padre y lo de todos sus tickets, separado por issue. |

El mismo reparto vale para los [acuerdos del triage](#acuerdos-del-triage).

El **Driver** lee los comentarios de cada issue una vez por arranque: una respuesta que llega con el **Run** en curso puede no entrar hasta el próximo **Resume**. El [preflight](preflight.md) lee los del issue y los de cada sub-issue abierto, y frena si no puede; los de un ticket que el **Run** publica, o de un sub-issue cerrado, se leen cuando un **Brief** los necesita, y si no se pueden leer el **Run** frena antes de invocar al **Atomic Agent**. En los dos casos, volvé a correr el comando.

## Acuerdos del triage

El triage suele dejar lo acordado en un comentario del issue, bajo un encabezado «Agent Brief». El **Driver** lo suma al **Brief** de los tres **Roles** en una sección «Acuerdos del triage», antes de «Preguntas y respuestas», que solo aparece si hay algo. Cada comentario va citado, así que sus encabezados no se confunden con los del **Brief**. El HumanEngineer no tiene que copiarlo al cuerpo.

**Dónde empieza.** En el último comentario con un encabezado de markdown «Agent Brief», de cualquier nivel, anterior a la primera pregunta del **Implementer** (o el último de todos, si no hay preguntas). Lo que el **Driver** reconoce es el encabezado: la línea entera, sin distinguir mayúsculas, con la misma regla que *Testing Decisions*. Nombrarlo en una oración no cuenta.

**Qué comentarios entran.** Ese comentario y los que le siguen hasta la primera pregunta, en orden, sin los que empiezan con un marcador de la factory, como el [**Run Summary**](auditoria.md#run-summary). Lo comentado antes del Agent Brief no entra: las notas de triage suelen traer opciones descartadas. Sin un Agent Brief en los comentarios, la sección no aparece. Desde la primera pregunta, todo va a [«Preguntas y respuestas»](#preguntas-y-respuestas), y ningún comentario aparece en las dos.

**Si el cuerpo ya tiene el encabezado «Agent Brief»**, el comentario del Agent Brief no se repite, pero los que le siguen entran igual.

**De quién.** El mismo filtro de las respuestas: `OWNER`, `MEMBER` o `COLLABORATOR`. Un Agent Brief o un comentario posterior de otro autor no entra y deja un aviso `WARN` en el [log](uso.md#log) que nombra a su autor. Un Agent Brief de otro autor tampoco cuenta para decidir dónde empieza: si llega después de uno con permisos, manda el anterior, con los comentarios que le siguen.

**Qué manda.** Lo más nuevo: una respuesta prevalece sobre lo acordado en el triage, y lo acordado en el triage prevalece sobre el cuerpo del issue. Dentro del triage, un comentario posterior prevalece sobre uno anterior. El **Brief** lo dice. No se mira la fecha de edición del cuerpo.
