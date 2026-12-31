# Stage de review

Después de la implementación, con el PR en draft, el **Driver**:

1. Hace `git fetch` y calcula el punto fijo: el merge-base de la rama del **Run** con `origin/<base>`, la rama de `github.base_branch`.
2. Cuenta las líneas cambiadas desde el punto fijo hasta `HEAD` con `git diff --numstat` (agregadas más borradas; un archivo binario no suma) y elige el modo del review. Hasta `review.single_agent_max_lines` líneas, inclusive, es `un agente`: el **Reviewer** revisa sin subagentes, en dos pasadas en su propio contexto, primero Standards y después Spec. Por encima, o con `0`, es `dos ejes`: el **Reviewer** solo orquesta y lanza un subagente por eje, que leen los estándares y el código; el del eje Spec recorre una por una las Implementation Decisions, y del mismo modo cada acuerdo de la sección «Acuerdos del triage» y cada respuesta de «Preguntas y respuestas», que el **Reviewer** le pasa completas porque el subagente no ve el **Brief**. El **Brief** trae el modo, las líneas y los archivos del diff en la sección «Modo de review», así que nadie corre `git diff` entero solo para ver que no está vacío. El modo se recalcula cada vez que el **Driver** invoca al **Reviewer**, también en un **Resume**.
3. Invoca al **Reviewer** ([`roles/reviewer/`](../../roles/reviewer)) en el worktree del **Run**, con el punto fijo y el issue como spec, junto con sus [acuerdos del triage](resume.md#acuerdos-del-triage) y sus [preguntas y respuestas](resume.md#preguntas-y-respuestas) si los hay, salvo en un **Resume** que [retoma un review sin terminar](#un-resume-que-retoma-el-review). Su **Brief** nombra en una sección propia la ruta de la [**Autonomy Policy**](implementacion.md#la-autonomy-policy) del cliente: en modo `dos ejes` el **Reviewer** se la pasa al subagente del eje Spec, para que la lea entera, y en modo `un agente` la usa en su pasada Spec. También trae, en la sección «Autonomous Decisions», las [**Autonomous Decisions**](implementacion.md#las-autonomous-decisions) ya registradas, que el **Driver** lee del **Run Ledger** cada vez que llega al review, así que siguen ahí después de un **Resume**: con **Breakdown** son las de todos los tickets, cada una con el suyo, y sin decisiones dice «Ninguna». En modo `dos ejes` el **Reviewer** se las pasa completas al subagente del eje Spec, y en modo `un agente` las usa en su pasada Spec. En el eje Spec, es un **Finding** una decisión que había que preguntar según la política, o una que no se contó; una permitida y contada no lo es, aunque el **Reviewer** hubiera elegido otra cosa. Sus **Findings** traen `axis` (`standards` o `spec`), `file`, `line` opcional, `summary` y `suggestion`, sin severidad. Un **Attempt** del **Reviewer** falla por `side_effect` si cambia `HEAD` o la rama, o si deja el worktree sucio; el siguiente arranca de un worktree recreado.

   El **Reviewer** no puede correr `make` ([runtime](runtime.md)), y su prompt se lo prohíbe también a sus subagentes: el **Gate** lo corre el **Driver**. Si en esta misma invocación el **Driver** corrió el **Gate** del ticket en verde sobre el commit que se revisa, el **Brief** lo dice en la sección «Gate». Si no lo sabe, como en un **Resume** que arranca en el review y puede traer commits ajenos, la sección no está y el **Reviewer** no afirma nada sobre el **Gate**. Una sospecha que solo se confirmaría corriendo un test va como **Finding** si el código la sostiene, y dice que el test no se corrió.
4. Si hay **Findings**, los publica en el PR (ver abajo) y después invoca al **Implementer** con todos ellos en la **Failure** `findings`, con sus propios **Attempts** (`attempts.review`) y el **Gate** del ticket, que se agotan y frenan igual que en la implementación. Su **Brief** trae la misma sección «Autonomous Decisions» que el del **Reviewer**; el **Implementer** de un ticket, en cambio, no recibe las de otro. Si un **Finding** dice que una decisión había que preguntarla, el **Implementer** devuelve `open_question` y el **Run** frena. Si solo faltó contarla, la cuenta y sigue. Una decisión que cambia otra es una entrada nueva que dice cuál reemplaza. La **Failure** `findings` nombra las carpetas protegidas que declara el runtime: si un **Finding** pide editar una, o el `AUTONOMY.md` de la raíz, el **Implementer** corrige el resto y registra una **Autonomous Decision** que dice qué quedó pendiente, sin devolver `blocked`, así el **Run** termina con el PR listo y el pendiente a la vista en el comentario de **Findings** y en el PR. Si lo que pide editarla es el ticket, sigue siendo `blocked`.
5. Commitea con `Refs #<n>`, `Factory-Run: <n>`, `Factory-Review: done` un `Behavior-Change:` por cada **Behavior Change** de las correcciones y el registro de sus [**Autonomous Decisions**](implementacion.md#las-autonomous-decisions) (vacío si no hubo **Findings**) y pushea. El PR muestra esas decisiones aparte: no las vio ningún **Reviewer**.

Hay una sola ronda: después de corregir no se vuelve a revisar, mientras el HumanEngineer mire el PR antes del merge. Otro review completo cuesta cerca de un cuarto del **Run**, se pagaría en casi todos (36 de 39), no garantiza terminar y no está claro que hubiera evitado los errores conocidos. Por eso el PR separa las decisiones tomadas al corregir, que no vio ningún **Reviewer**. La política, el registro de las decisiones y la ronda única están en el [ADR «La Autonomy Policy»](../adr/0008-autonomy-policy.md).

Si el **Implementer** de la ronda devuelve `open_question`, la pregunta va al issue, `ready-for-agent` pasa a `needs-info`, el PR queda en draft y no se commitea ninguna corrección de esa ronda.

## Los **Findings** en el PR

Apenas acepta el **Report** del **Reviewer**, y antes de invocar al **Implementer**, el **Driver** publica los **Findings** en un comentario del PR del **Run**, igual en un **Direct Run** que en un **Run** con **Breakdown**. Los publica el **Driver**, nunca el **Reviewer**, y solo si hay **Findings**: sin ellos no hay comentario, y un **Attempt** fallido del **Reviewer** no publica nada.

Es un comentario por cada **Resume** que invoca al **Reviewer**, con el marcador `<!-- factory:review-findings resume=<r> -->`: si un **Resume** repite el review, su comentario se suma al anterior, sin reemplazarlo. Debajo del marcador lleva un bloque oculto, `<!-- factory:review-findings-data … -->`, con un JSON de los **Findings** completos (`axis`, `file`, `line`, `summary` y `suggestion`, sin recortes) y el commit revisado, que es lo que lee un **Resume** que [retoma el review](#un-resume-que-retoma-el-review). El JSON escapa `<`, `>` y `&`, así que ningún texto de un **Finding** cierra el comentario HTML. Después tiene una lista numerada, separada por eje (un eje sin **Findings** no lleva título), con el archivo, la línea si la hay, el resumen y la sugerencia, y un estado para toda la lista, que el **Driver** actualiza en el mismo comentario:

- «corrección pendiente», al publicarlo;
- «corregidos en `<commit>`», después del push, y al lado de cada **Finding** qué se hizo con él;
- «sin corregir: el **Run** frenó por `<causa>`», con la misma causa que la salida del [**Run Summary**](auditoria.md#run-summary) (por ejemplo, `gate` (`make check`) en review), si el **Stage** de review frena después de publicarlo. El detalle del error queda en la terminal y en el [log](uso.md#log).

```markdown
<!-- factory:review-findings resume=0 -->
<!-- factory:review-findings-data
{"commit":"<commit revisado>","findings":[…]}
-->
## Findings del Reviewer

Estado: corregidos en abc1234.

### Standards

1. `driver/pr.go:42`: <qué está mal>
   Sugerencia: <cómo corregirlo>
   Qué se hizo: <qué hizo el Implementer> (corrección)

### Spec

2. `driver/pr_test.go`: <qué está mal>
   Sugerencia: <cómo corregirlo>
   Qué se hizo: <qué quedó pendiente> (**Autonomous Decision**)
```

«Qué se hizo» sale del **Report** de la corrección, que trae en `findings` una entrada por **Finding**, por su número en la **Failure** `findings` del **Brief**: `finding`, `action` (qué se hizo, en una línea) y `kind` (`correction` o `autonomous_decision`). El **Brief** numera los **Findings** en el orden del **Reviewer**, y el comentario por eje: el **Driver** pone cada entrada al lado de su **Finding**. Antes de correr el **Gate**, el **Driver** comprueba que estén todos, sin repetidos ni números que no existen, y que una entrada `autonomous_decision` venga con alguna decisión en `autonomous_decisions`. Si no, el **Attempt** falla por `schema`, y el siguiente recibe qué faltó, los **Findings** y el **Report** anterior. Vale igual para los **Findings** que retoma un **Resume**.

Publicar los **Findings** nunca es un **Gate**: si el comentario no se puede crear o actualizar, o supera los 65536 caracteres que acepta GitHub (no se corta ni se divide), el **Driver** deja un aviso en el [**Run Summary**](auditoria.md#run-summary) y el **Run** sigue igual. Si el proceso muere antes de actualizar el estado, el comentario queda en «corrección pendiente» hasta que un **Resume** retome ese review: lo que dice si la corrección se hizo es el commit con `Factory-Review: done`.

## Un **Resume** que retoma el review

Si el **Run** frenó en la ronda de corrección (`open_question`, **Gate** agotado, **Report** fuera de schema, timeout o cualquier otro freno), el commit con `Factory-Review: done` no llegó a la rama y los **Findings** ya están en el PR. El **Resume** que llega al Stage de review no vuelve a invocar al **Reviewer**:

1. Lee el comentario de **Findings** del **Resume** anterior más reciente que publicó uno, y su bloque oculto.
2. Si el commit guardado es el `HEAD` de la rama del **Run**, invoca al **Implementer** con esos **Findings** en la **Failure** `findings`, igual que la primera vez, y sigue el review desde ahí: commit con `Factory-Review: done`, push y Stage de PR.
3. Actualiza ese mismo comentario, con su marcador original, sin crear otro: pasa a «corrección pendiente» y termina en «corregidos en `<commit>`», con qué se hizo con cada **Finding**, o en «sin corregir», como cualquier review.

El **Reviewer** corre como siempre si no hay comentario de **Findings** (el freno fue antes de publicarlos, durante el review o no se pudieron publicar), si su bloque oculto falta o no se puede leer, si GitHub no deja leerlo (con un aviso en el [**Run Summary**](auditoria.md#run-summary)) o si la rama tiene otro `HEAD`, por ejemplo un commit del HumanEngineer. El **Driver** sigue sin leer `.factory/` para decidir: los **Findings** salen del PR.

El **Resume** que retoma el review no vuelve a registrar los **Findings** en el **Run Summary**: cada uno cuenta una vez, en el **Resume** que lo produjo. Su ronda de corrección sí suma a las rondas de corrección.
