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

Todo lo que el **Driver** informa sale por un único logger (`log/slog`, formato texto): cada línea lleva su hora (`time=`), su nivel (`level=INFO`, `WARN` o `ERROR`) y el mensaje en español. El log se ve en la terminal y además se agrega al final de `.factory/issue-<n>/driver.log`, un archivo por issue que acumula todos los arranques: ninguno borra lo que escribió otro, y el **Driver** no lo rota ni lo borra.

- Con nivel `INFO`: el preflight en verde, el PR listo, cada ticket que arranca en un **Run** con **Breakdown**, y el comienzo y el final de cada **Attempt**. Las dos líneas de un **Attempt** llevan su **Stage**, su **Role**, su ticket (el propio issue en un **Direct Run** y en los **Stages** de review y PR), su número y su **Resume**, y la del final suma su resultado (`outcome`) y, si falló, su causa (`cause`) y, si la causa es el **Gate**, `target=factory-gate`. Un **Attempt** cortado antes de tener resultado, por ejemplo porque se canceló el **Run**, termina con `outcome=error` y el error.
- Con nivel `INFO`, también el comienzo (`empieza el Gate`) y el final (`termina el Gate`) de cada **Gate** del ticket: el de cada **Attempt**, el que corre después del merge de un ticket y el final del PR. Llevan los mismos atributos que las líneas del **Attempt**: **Stage**, **Role**, ticket, número de **Attempt** y **Resume**. El **Gate** después del merge y el final no son de un **Attempt**, así que llevan `attempt=0`: el primero, `stage=integration`, `role=implementer` y el ticket mergeado; el final, `stage=pr`, `role=pr_writer` y el issue. La línea del final suma el resultado: `outcome=ok`, `outcome=failed` con `target=factory-gate` si quedó en rojo, o `outcome=error` y el error si no se pudo correr. Entre las dos líneas, el **Atomic Agent** ya devolvió su **Report** y lo que corre es el **Gate**. El preflight tiene sus propias líneas.
- Con nivel `WARN`: cada aviso que entra en el [**Run Summary**](auditoria.md#run-summary), el aviso de un **Run Summary** que no se pudo publicar, cada comentario de un autor sin permisos que [no entra en el **Brief**](resume.md#preguntas-y-respuestas) y cada aviso del contrato del cliente en el preflight.
- Con nivel `ERROR`: la causa por la que frena el **Run**, incluida una falla del preflight.

Los errores anteriores a conocer el issue (argumentos inválidos o el [guard de un **Run** dentro de otro](#un-run-no-lanza-otro)) van solo a la terminal, sin formato de log, y no crean ningún archivo.

El log nunca es un **Gate**: si `driver.log` no se puede abrir o escribir, el **Driver** avisa en la terminal, sigue solo con ella y el **Run** da el mismo resultado. El **Driver** nunca lee `driver.log` para decidir.

Mientras corre, el **Driver** además mantiene tomado `.factory/issue-<n>/driver.lock` con `flock`, desde que abre el log hasta que termina, con cualquier salida. El sistema operativo lo suelta si el proceso muere, aunque lo maten con `SIGKILL`. Así, quien mira `.factory/` distingue un **Run** vivo de uno interrumpido: si no puede tomar el bloqueo sin esperar, el **Driver** sigue corriendo; si puede, y el último arranque del log no tiene salida, el **Run** se interrumpió. El bloqueo solo informa, igual que el log: no impide lanzar otro **Driver** y el **Driver** nunca lo lee para decidir. Si no lo puede crear o tomar, por ejemplo porque otro **Driver** del mismo issue ya lo tiene, reintenta durante unos 100 ms y después avisa con nivel `WARN` y el **Run** da el mismo resultado. Un **Run** que arrancó con un **Driver** anterior a este bloqueo no lo tiene hasta su próximo **Resume**. El transcript de cada **Attempt** (`events.jsonl`) y los logs del **Gate** van aparte, en sus carpetas de [`.factory/`](auditoria.md#factory).
