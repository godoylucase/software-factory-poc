# Uso

Desde la raíz del repo:

```bash
make factory ISSUE=<n>
```

El target viene de [`factory.mk`](../../factory.mk), que el `Makefile` del cliente incluye (ver [Contrato del cliente](contrato-del-cliente.md#contrato-del-cliente)). Compila y corre el **Driver** desde el código fuente sobre el issue `<n>`. Sin `ISSUE` (o con un valor que no es un número de issue) falla con un mensaje de uso. No forma parte de `make check`.

## Un Run no lanza otro

El **Driver** pone `FACTORY_RUN=<n>` en su entorno, así que la heredan todos los procesos que lanza: el **Gate**, los **Atomic Agents**, `git` y `gh`. Si al arrancar ya encuentra `FACTORY_RUN` con un valor, falla en el acto, antes de leer la config, tocar el repo o hablar con GitHub: dice que ya hay un **Driver** corriendo para el issue de la marca y que un **Run** no puede lanzar otro. Si la variable quedó en tu shell por error, borrala (`unset FACTORY_RUN`) y volvé a correr.

Además borra de su entorno las variables que le pasa make (`MAKEFLAGS`, `MFLAGS`, `MAKELEVEL`, `MAKEOVERRIDES` e `ISSUE`), para que un `make` dentro del **Gate** no herede el `ISSUE` del **Run**.

El exit code es 0 solo cuando el PR queda listo para review (o ya lo estaba). Si el **Run** frena, el mensaje dice la causa, el **Stage**, el **Attempt** y qué tenés que hacer.

## Log

Todo lo que el **Driver** informa sale por un único logger (`log/slog`): cada línea lleva su hora (`time`), su nivel (`level`: `INFO`, `WARN` o `ERROR`), el mensaje en español (`msg`) y sus atributos. El log se ve en la terminal en formato texto (`time=… level=INFO msg=…`) y además se agrega al final de `.factory/issue-<n>/driver.log` con las mismas líneas en JSON, un objeto por línea, que se lee a mano con `jq`:

```bash
jq -c 'select(.msg == "termina la Operation") | {operation, stage, outcome, duration_ms}' .factory/issue-<n>/driver.log
```

`driver.log` es un archivo por issue que acumula todos los arranques: ninguno borra lo que escribió otro, y el **Driver** no lo rota ni lo borra. Por eso un mismo `driver.log` puede tener líneas en texto, de un **Driver** anterior a este formato, seguidas de líneas en JSON. El schema de una línea es el tipo `LogLine` de [`driver/logline.go`](../../driver/logline.go), con sus atributos (`stage`, `role`, `ticket`, `attempt`, `resume`, `operation`, `outcome`, `cause`, `target`, `error` y `duration_ms`), y `ParseLogLine` es su único decodificador: lee cada línea en el formato que tenga. Los mensajes y la lista de **Operations** están en [`driver/signals.go`](../../driver/signals.go). El [**Dashboard**](dashboard.md) lee el log solo a través de ese decodificador.

- Con nivel `INFO`: el preflight en verde, el PR listo, cada ticket que arranca en un **Run** con **Breakdown**, y el comienzo y el final de cada **Attempt**. Las dos líneas de un **Attempt** llevan su **Stage**, su **Role**, su ticket (el propio issue en un **Direct Run** y en los **Stages** de review y PR), su número y su **Resume**, y la del final suma su resultado (`outcome`) y, si falló, su causa (`cause`) y, si la causa es el **Gate**, `target=factory-gate`. Un **Attempt** cortado antes de tener resultado, por ejemplo porque se canceló el **Run**, termina con `outcome=error` y el error.
- Con nivel `INFO`, también el comienzo (`empieza el Gate`) y el final (`termina el Gate`) de cada **Gate** del ticket: el de cada **Attempt**, el que corre después del merge de un ticket y el final del PR. Llevan los mismos atributos que las líneas del **Attempt**: **Stage**, **Role**, ticket, número de **Attempt** y **Resume**. El **Gate** después del merge y el final no son de un **Attempt**, así que llevan `attempt=0`: el primero, `stage=integration`, `role=implementer` y el ticket mergeado; el final, `stage=pr`, `role=pr_writer` y el issue. La línea del final suma el resultado: `outcome=ok`, `outcome=failed` con `target=factory-gate` si quedó en rojo, o `outcome=error` y el error si no se pudo correr. Entre las dos líneas, el **Atomic Agent** ya devolvió su **Report** y lo que corre es el **Gate**. El preflight tiene sus propias líneas.
- Con nivel `INFO`, también el comienzo (`empieza la Operation`) y el final (`termina la Operation`) de cada **Operation**, el trabajo del **Driver** entre un **Attempt** y otro. La lista es cerrada:

  | `operation` | Qué hace el **Driver** |
  | --- | --- |
  | `preflight` | el [preflight](preflight.md) entero, con las **Operations** que corren adentro: `fetch_base`, `create_worktree` y `remove_worktree` de su worktree. |
  | `fetch_base` | `git fetch` de `origin`, en el preflight y antes del review y del PR. |
  | `create_worktree` | crea o recrea un worktree: el del preflight, el del **Run** o el de un ticket. |
  | `remove_worktree` | borra un worktree: el del preflight, el de un ticket integrado o el del **Run** con el PR listo. Si el del preflight no se puede borrar, la **Operation** termina con `error` y el **Run** sigue: el próximo preflight lo recrea. |
  | `merge_ticket` | mergea la punta de la rama de integración en la rama de un ticket. Un merge con conflictos termina con `outcome=failed` y `cause=conflict`, la **Failure** que recibe el **Implementer**. |
  | `push` | pushea la rama del **Run**. |
  | `publish_ticket` | publica en GitHub un ticket del **Breakdown**: crea su sub-issue y, una vez creados todos, marca sus bloqueos. Un ticket con sub-issue y bloqueos tiene dos: la del sub-issue y la de sus bloqueos. El comentario que marca el **Breakdown** como publicado no es una **Operation**. |
  | `publish_run_summary` | publica o actualiza el comentario del [**Run Summary**](auditoria.md#run-summary). Si no se puede, termina con `error` y el **Run** sigue. |
  | `sync_pr` | abre o actualiza el PR del **Run**: el cuerpo en draft o, en el **Stage** de PR, el título, el cuerpo final y el listo para review. |

  Las dos líneas llevan `operation` y su `ticket`: el ticket en el que trabaja o, si no trabaja en uno, el propio issue, como el preflight, el **Run Summary** y la publicación, que corre antes de que los tickets tengan número. Si la **Operation** corre en un **Stage**, llevan también su `stage` y su `resume`; la del **Run Summary**, que corre fuera de los **Stages**, lleva su `resume`, y las del preflight no lo llevan, porque el preflight corre antes de que el **Driver** sepa qué **Resume** es. La línea del final suma `duration_ms`, la duración en milisegundos, y `outcome`: `ok`; `failed` con `cause=conflict`, solo en un `merge_ticket` con conflictos; o `error` si falló. La causa de un `error`, si frena el **Run**, la dice la línea de nivel `ERROR`. Un **Attempt** y un **Gate** no son **Operations** y no llevan estas líneas. Un `driver.log` de un **Driver** anterior no tiene **Operations** hasta su próximo **Resume**.
- Con nivel `WARN`: cada aviso que entra en el [**Run Summary**](auditoria.md#run-summary), el aviso de un **Run Summary** que no se pudo publicar, cada comentario de un autor sin permisos que [no entra en el **Brief**](resume.md#preguntas-y-respuestas) y cada aviso del contrato del cliente en el preflight.
- Con nivel `ERROR`: la causa por la que frena el **Run**, incluida una falla del preflight.

Los errores anteriores a conocer el issue (argumentos inválidos o el [guard de un **Run** dentro de otro](#un-run-no-lanza-otro)) van solo a la terminal, sin formato de log, y no crean ningún archivo.

El log nunca es un **Gate**: si `driver.log` no se puede abrir o escribir, el **Driver** avisa en la terminal, sigue solo con ella y el **Run** da el mismo resultado. El **Driver** nunca lee `driver.log` para decidir.

Mientras corre, el **Driver** además mantiene tomado `.factory/issue-<n>/driver.lock` con `flock`, desde que abre el log hasta que termina, con cualquier salida. El sistema operativo lo suelta si el proceso muere, aunque lo maten con `SIGKILL`. Así, quien mira `.factory/` distingue un **Run** vivo de uno interrumpido: si no puede tomar el bloqueo sin esperar, el **Driver** sigue corriendo; si puede, y el último arranque del log no tiene salida, el **Run** se interrumpió. El bloqueo solo informa, igual que el log: no impide lanzar otro **Driver** y el **Driver** nunca lo lee para decidir. Si no lo puede crear o tomar, por ejemplo porque otro **Driver** del mismo issue ya lo tiene, reintenta durante unos 100 ms y después avisa con nivel `WARN` y el **Run** da el mismo resultado. Un **Run** que arrancó con un **Driver** anterior a este bloqueo no lo tiene hasta su próximo **Resume**. El transcript de cada **Attempt** (`events.jsonl`) y los logs del **Gate** van aparte, en sus carpetas de [`.factory/`](auditoria.md#factory).
