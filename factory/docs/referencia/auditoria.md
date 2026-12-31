# Run Summary

Un único comentario en el issue, con el marcador `<!-- factory:run-summary -->`, un bloque legible y un JSON embebido. Registra el modo (**Direct Run** o **Breakdown**, con los tickets publicados), cada **Attempt** con su número de **Resume** (0 en la primera invocación, el de su carpeta `attempts/resume-<r>/`), su resultado y su causa (y su ticket, en los **Attempts** de implementación e integración de un **Run** con **Breakdown**), las preguntas abiertas del **Implementer** en el campo `questions` del JSON, agrupadas por ticket (el issue en un **Direct Run** y en la corrección) y cada una con `question`, `recommendation`, lo que recomienda, y `reason`, por qué pregunta (`doubt`, `ask_always` o `contradiction`), que el bloque legible muestra como duda, «Preguntar siempre» o contradicción, las [**Autonomous Decisions**](#autonomous-decisions) en el campo `decisions`, los **Findings** por eje, las rondas de corrección, cada **Finding** del **Reviewer** en el campo `review_findings` del JSON (con `resume`, `axis`, `file`, `line` si la hay y `summary`; la sugerencia va solo en el [comentario del PR](review.md#los-findings-en-el-pr)), los tokens por **Role**, con el modelo y el runtime, la cantidad de **Resumes**, cada salida con su **Stage** y su causa (`pr_ready`, `blocked`, `open_question`, `runtime` cuando una falla del runtime frena sin reintentar, la causa del último **Attempt** de un **Stage** agotado o `error`), con el target `factory-gate` cuando la causa es `gate`, y el tiempo de reloj desde el primer arranque hasta el PR listo (`null` hasta entonces).

El **Run Summary** es el primer comentario que empieza con su marcador, sin contar espacios, y cuyo autor GitHub informa como `OWNER`, `MEMBER` o `COLLABORATOR`. Uno de otro autor, o que nombra el marcador en el medio, no cuenta: el **Driver** no lo lee ni lo edita, y publica el suyo aparte ([De quién son las marcas](resume.md)).

El **Run Summary** también dice dónde se fue el tiempo:

- **Cada Attempt** suma `seconds`, lo que duró desde que se invoca al **Atomic Agent** hasta que el **Attempt** termina, con su **Gate** incluido; `turns`, los turnos del **Atomic Agent**; y `tools`, las herramientas que usó, como cantidad por nombre de herramienta. Los turnos y las herramientas los informa el runtime: el adapter `claude` saca los turnos del `num_turns` del evento `result` y cuenta cada bloque `tool_use` del stream una vez. Si el runtime no los informa, quedan en `null`, sin aviso.
- **`gates`** lista cada **Gate** que corrió, en el orden en que terminó: `stage`, `resume`, `ticket` (omitido en un **Direct Run** y en los **Stages** de review y PR, como en los **Attempts**), `attempt` (0 para un **Gate** de fuera de un **Attempt**: el que sigue al merge de un ticket y el final), `seconds`, `outcome` (`ok` o `failed`) y `target`, el target que falló. Un **Gate** que ni siquiera pudo correr no se registra. El **Gate** del [preflight](preflight.md) tampoco se registra, ni en `gates` ni en `stages`: corre antes de que el **Driver** lea el **Run Summary** y fuera de todo **Stage**; su log queda en `preflight/<k>/`.
- **`stages`** tiene el tiempo de reloj de cada **Stage** en cada **Resume**, en `seconds`: desde que empieza su primer **Attempt** o **Gate** hasta que termina el último. Los tickets que corren en paralelo cuentan una vez, así que la duración de un **Stage** no es la suma de sus **Attempts**. Un **Stage** que se corta por una salida (la que frena el **Run**, o una con un **Attempt** o un **Gate** sin terminar) se mide hasta la salida.
- **Cada salida** suma `started_at`, la hora del arranque del **Driver** del que salió, y `exited_at`, la hora de la salida, en UTC. Con ellas, [`factory-stats`](estadisticas.md) calcula cuánto se esperó al HumanEngineer.

La duración de los **Attempts**, los **Gates** y los **Stages** no incluye el tiempo con la máquina suspendida: se observó en macOS, donde un **Attempt** que cruza una suspensión dura bastante menos que la diferencia entre la hora en que empezó y la hora en que terminó. El tiempo de reloj desde el primer arranque hasta el PR listo y la espera al HumanEngineer, que salen de horas registradas, sí lo incluyen.

El bloque legible muestra la duración y los turnos de cada **Attempt**, una tabla de los **Gates** con su duración y una de la duración de cada **Stage** por **Resume**, con `null` donde falta el dato.

Los tokens de entrada van separados en tres, porque se cobran muy distinto: los nuevos (`uncached_input`), los que escriben el cache (`cache_write`) y los que se leen del cache (`cache_read`); la salida va en `output`. Un **Atomic Agent** que trabaja muchos turnos vuelve a mandar el contexto entero en cada uno, y casi todo sale del cache, así que el desglose dice si un **Run** caro lo fue por trabajo nuevo o por releer el mismo contexto. No se guarda un total de entrada: quien lo necesite lo calcula. Cada fila suma cada campo por separado sobre los **Attempts** del **Role**, y la tabla del bloque legible tiene las columnas Role, Runtime, Modelo, Nuevos, Escritura de cache, Lectura de cache y Salida, con `null` donde falta el dato. Un runtime que no separa el cache registra toda la entrada como nuevos y los dos campos de cache en `null`, con un aviso que dice el **Attempt** y su **Resume**.

Se acumula entre **Resumes**: el **Driver** lee el comentario anterior solo para sumarle la medición, nunca para decidir un **Stage**. Si no lo puede leer, avisa y la medición arranca de cero, salvo el número de **Resume**, que sigue al de las carpetas de `attempts/`. Un **Run Summary** de un **Driver** anterior, sin el número de **Resume** de cada **Attempt**, se lee igual y esos **Attempts** quedan con 0; uno sin `review_findings` se lee, sin avisos, como una lista vacía. Uno que guardaba cada pregunta solo como texto se lee sin error, con la pregunta y sin `recommendation` ni `reason`, que no se escriben al volver a publicarlo. Uno sin los tiempos se lee sin error, con `seconds`, `turns` y `tools` de cada **Attempt**, `started_at` y `exited_at` de cada salida, y `gates` y `stages`, en `null`; un **Resume** sobre él conserva esas filas en `null` y registra las nuevas con sus valores. Uno que sumaba toda la entrada en `input`, sin `uncached_input`, se lee con los tres campos de entrada en `null` y la salida como está, con un aviso que dice que el **Run Summary** anterior no separaba el cache: los tokens de entrada de ese **Run** quedan incompletos y no se reconstruyen desde `.factory/`. Si el runtime no informa los tokens, quedan en `null` con un aviso que dice el **Attempt** y su **Resume**. Si el comentario no se puede publicar, el **Driver** avisa y el **Run** sigue: la medición nunca es un **Gate**. Cada aviso del **Run Summary** sale además en el [log](uso.md#log) con nivel `WARN`.

## Autonomous Decisions

`decisions` lista las **Autonomous Decisions** del **Run**, de la más vieja a la más nueva, copiadas del [**Run Ledger**](implementacion.md) cuando el **Driver** pushea su commit a la rama del **Run**: `resume`, el **Resume** del arranque que la pusheó; `ticket`, el del commit (el issue en un **Direct Run** y en la corrección); `origin`, de qué **Report** aceptado salió (`implementation`, `integration` o `review`, la corrección); y los cuatro datos, `decision`, `chosen`, `discarded` y `reason`, como los guarda el commit, con cada salto de línea vuelto un espacio. Como cada commit llega una vez a la rama del **Run**, un **Resume** no las vuelve a copiar: conserva las de los arranques anteriores y suma las suyas. Un commit que nunca llega a la rama, como el de un ticket cuya integración frena y que el **Resume** vuelve a implementar, no suma las suyas, igual que en el PR. El bloque legible las muestra en «Autonomous Decisions», cada una con su ticket, su **Resume**, su origen (en la implementación, en la integración o al corregir el review) y sus cuatro datos, o «Ninguna.» si no hubo.

Un **Run Summary** de un **Driver** anterior, sin `decisions`, se lee sin error, con sus preguntas, y las decisiones quedan en `null`: desconocidas, no cero. El bloque legible lo dice, y un **Resume** sobre él las deja en `null` aunque commitee decisiones nuevas, porque las de sus primeros arranques no se conocen; esas siguen en el PR, que las lee del **Run Ledger**. [`factory-stats`](estadisticas.md) cuenta las de cada **Run** terminado.

# `.factory/`

Carpeta local, ignorada por git, para auditoría. `tickets.json` es la única entrada que el **Driver** lee de ahí: junto con los sub-issues del issue, decide si corre con **Breakdown** y, mientras la publicación no termine, qué tickets publicar. Todo lo demás lo escribe el **Driver** y nunca lo lee para decidir. Fuera de una publicación cortada, se puede borrar en cualquier momento sin cambiar el resultado de un **Resume**.

Cada invocación del **Driver** escribe su auditoría en carpetas propias: ninguna pisa la de otra. Las excepciones son `driver.log`, el [log](uso.md#log) del issue, al que cada invocación agrega sus líneas al final sin borrar las anteriores, y `driver.lock`, el [bloqueo](uso.md#log) que cada invocación toma mientras corre, sin escribir nada adentro.

- Los **Attempts**, el **Gate** después del merge y el **Gate** final van a `attempts/resume-<r>/`, donde `<r>` es el número de **Resume** de la invocación. El número es el siguiente a la cantidad de **Resumes** del **Run Summary** anterior, o 0 si no hay uno; si esa carpeta ya existe (por ejemplo, porque el **Run Summary** anterior no se pudo leer), el **Driver** toma el primer número siguiente cuya carpeta no exista. El **Run Summary** registra ese número en cada **Attempt**. La numeración de los **Attempts** vuelve a 1 en cada **Resume**: la carpeta es lo que separa los de cada invocación.
- El preflight corre antes de leer el **Run Summary**, así que no sabe su número de **Resume**: sus logs van a `preflight/<k>/`, con `<k>` el primer número desde 1 cuya carpeta no exista. Cuenta todos los arranques, también los que frenan en el preflight, así que no coincide con el número de **Resume**.

Para elegir la carpeta, el **Driver** solo mira qué carpetas existen, nunca lo que tienen.

Las rutas de este árbol, las ramas y los worktrees los nombra un solo paquete, [`workspace`](../../workspace/workspace.go), que leen el **Driver** y el **Dashboard**: cambiar el layout es cambiar ese paquete. La carpeta de un **Attempt** se pide con los mismos atributos de sus líneas del [log](uso.md#log) (`stage`, `role`, `ticket`, `attempt` y `resume`), así que quien lee el log llega a la carpeta sin conocer la regla de sus nombres.

```
.factory/issue-<n>/
├── tickets.json                    # el Breakdown local que escribe /to-tickets
├── driver.log                      # el log del Driver, acumulado entre arranques
├── driver.lock                     # el bloqueo que el Driver mantiene tomado mientras corre
├── preflight/<k>/factory-gate.log  # el Gate sobre la base de cada arranque (1 el primero)
├── worktrees/
│   ├── run/                        # el worktree del Run (se borra con el PR listo)
│   ├── preflight/                  # el worktree de la base durante el preflight (se borra al terminarlo)
│   └── ticket-<t>/                 # el worktree de cada ticket (se borra al integrarlo)
└── attempts/
    └── resume-<r>/                     # los Attempts de la invocación del Resume <r> (0 la primera)
        ├── implementation-<k>/         # cada Attempt del Implementer de un Direct Run
        │   ├── brief.md                # el Brief del Attempt
        │   ├── events.jsonl            # el transcript en vivo del Attempt
        │   ├── report.json             # el Report crudo
        │   ├── tokens.json             # los tokens, o null
        │   └── gate/factory-gate.log   # el Gate del ticket
        ├── ticket-<t>-<k>/             # cada Attempt del Implementer del ticket <t>
        ├── ticket-<t>-merge/gate/      # el Gate del ticket <t> después del merge sin conflictos
        ├── ticket-<t>-integration-<k>/ # cada Attempt de la integración del ticket <t>
        ├── review-reviewer-<k>/        # cada Attempt del Reviewer (sin Gate)
        ├── review-implementer-<k>/     # cada Attempt de la ronda de correcciones
        ├── pr-pr_writer-<k>/           # cada Attempt del PR Writer (sin Gate)
        └── pr/gate/factory-gate.log    # el Gate final
```
