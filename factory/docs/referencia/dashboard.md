# Dashboard

Desde la raíz del repo:

```bash
make factory-dashboard
```

Abre el **Dashboard**, una página local con los **Runs** que hay en la `.factory/` de cada worktree del repo, así un **Run** lanzado desde otro worktree también aparece. Es un programa aparte del **Driver** ([`cmd/dashboard`](../../cmd/dashboard)), con la página (HTML, CSS y JavaScript simples, las fuentes y el monograma) incluida en el binario: corre desde el código fuente con `go run`, sin paso de compilación ni Node. Como los otros targets de [`factory.mk`](../../factory.mk), necesita Go y, si falta, lo dice. La dirección sale en la terminal, el navegador la abre solo cuando el sistema sabe cómo (`open` en macOS, `xdg-open` en Linux) y `Ctrl+C` lo cierra. No forma parte de `make check`.

Solo mira: no lanza ni frena **Runs**, no cambia etiquetas ni escribe en GitHub, y no escribe en ningún lado, ni siquiera en `.factory/`. Relee `.factory/` cada vez que la página pide la lista, y la página la pide cada dos segundos.

Los worktrees salen de `git worktree list`, sin config: da lo mismo desde cuál se abra. Si `git` no los puede listar, el **Dashboard** lee solo la `.factory/` del checkout. Un worktree sin `.factory/`, o que ya no existe en el disco, no aporta filas y no rompe la lista.

También lee GitHub con `gh`, en el repo y la rama base de `factory.json`, igual que el **Driver** y `factory-doctor`. Lo consulta una vez por minuto, y el botón «Consultar GitHub» lo fuerza en el momento. Si `gh` falla, la lista sigue con lo local y con el último dato que tenía de GitHub, y dice el error y de cuándo es ese dato. Si falta `factory.json` o el **Driver** lo rechazaría, la página muestra solo lo local y sugiere `make factory-doctor`.

Hay una fila por issue con carpeta `issue-<n>` en alguna `.factory/`, con el issue, el estado de su **Run**, el worktree, la hora de la última línea de `driver.log` y su mensaje. Si el issue tiene carpeta en varios worktrees, la fila muestra el que tiene el **Run** en curso o, si no hay ninguno, el de actividad más reciente, con `+<cantidad>` de los otros, que quedan en un selector dentro del detalle. Se suma una fila por cada issue abierto con `ready-for-agent` o `needs-info` que todavía no tiene carpeta, con «sin carpeta» en la columna del worktree, salvo los sub-issues de un **Run** con **Breakdown** de la lista: esos tickets se ven en el detalle de su issue. El estado sale del [bloqueo y del log](uso.md#log) y de GitHub:

| Estado | Cuándo |
| --- | --- |
| necesita respuesta | el issue, o un ticket abierto de su **Breakdown**, está en `needs-info` y su **Driver** no tiene tomado `driver.lock`. |
| frenado | la última línea del log es la del **Run** que frenó (`el Run del issue #<n> frenó: …`, nivel `ERROR`). |
| interrumpido | nadie tiene tomado `driver.lock` y el último arranque del log no tiene salida: su última línea no es la de un freno ni la del PR listo. |
| en curso | un **Driver** tiene tomado `driver.lock`, diga lo que diga el log o GitHub. |
| sin datos | falta `driver.log`, está vacío, no se puede leer o ninguna de sus líneas tiene el formato del log, y GitHub no dice nada que lo complete. |
| listo | el issue está abierto con `ready-for-agent` y no tiene carpeta, o su carpeta está «sin datos». |
| PR listo | la última línea del log es la del PR listo para review o, si el log no dice nada, GitHub tiene abierto y fuera de borrador el PR de la rama `factory/issue-<n>` contra la rama base. |
| mergeado | GitHub tiene mergeado el PR de la rama `factory/issue-<n>` contra la rama base, salvo que el **Driver** esté en curso. |

La lista va por urgencia, en el orden de la tabla: primero lo que necesita al HumanEngineer (necesita respuesta, frenado e interrumpido), después lo que corre, lo que espera y al final lo terminado. Dentro de un mismo estado, primero el de actividad más reciente. Una carpeta vieja, o a la que le faltan archivos, aparece con «sin datos» en lo que falte, y una que no se puede leer no rompe la página.

El número de cada fila abre el detalle del issue (`/issues/<n>`), que se relee igual que la lista y consulta GitHub con la misma cadencia y su propio botón. Muestra el worktree (con un selector que abre el detalle en cada uno de los otros, con su estado, si hay varios), si el bloqueo está tomado, el log del último arranque y los tickets del **Run**: los sub-issues del issue en el orden de GitHub, o el propio issue en un **Direct Run**, cada uno con su id local del **Breakdown**, los issues que lo bloquean, los commits `Refs #<t>` con `Factory-Run: <n>` del **Run Ledger** de la rama del **Run** (`origin/factory/issue-<n>`, o la local si no hay remota), desde la rama base de `factory.json`, y su estado:

| Estado | Cuándo |
| --- | --- |
| integrado | la rama del **Run** tiene su commit `Refs #<t>` con `Factory-Run: <n>`. En un **Direct Run**, además, el **Run** no está en curso, frenado ni interrumpido: hasta el PR listo, su commit no lo termina. |
| necesita respuesta | está en `needs-info`. |
| en curso | el **Driver** tiene tomado el bloqueo y, en el último arranque, el ticket tiene un **Attempt** o un **Gate** empezado y sin terminar, o, en un **Direct Run**, cualquier **Attempt**. Dice quién trabaja: el **Role** del **Atomic Agent** o el **Gate**. |
| esperando integración | en un **Breakdown**, el **Driver** tiene tomado el bloqueo y el último **Attempt** de implementación del ticket terminó bien. |
| frenado | nadie tiene tomado el bloqueo y el ticket tuvo un **Attempt** en el último arranque o, en un **Direct Run**, el **Run** frenó o se interrumpió. |
| bloqueado | uno de los issues que lo bloquean no está integrado ni cerrado. |
| listo | ninguno de los anteriores. |

Sin GitHub, los tickets de un **Breakdown** no se conocen y el detalle lo dice. Cuando el **Run** necesita al HumanEngineer, el detalle muestra el próximo paso según la causa, con el mismo texto que [Resume](resume.md#resume): el link a cada pregunta en `needs-info`; `make factory-doctor` si el preflight frenó por el contrato; y el link al PR si está listo para review. En cualquier otro freno, o en una interrupción, va `make factory ISSUE=<n>` precedido de `cd` al worktree del **Run**, listo para copiar, con el texto de su causa: la falla `runtime` que frena sin reintentar, el ticket sin `ready-for-agent` o bloqueado por un issue de afuera del **Run**, y la publicación cortada se reconocen por el mensaje de la salida del log; el resto tiene el texto del **Gate** agotado.

El detalle también tiene la línea de tiempo del **Run**: cada **Resume** con sus **Attempts** en el orden en que empezaron según el log (los que no tienen líneas van después, por **Stage**, ticket, **Role** y número), cada uno con su **Stage**, su **Role**, su ticket, su resultado y su causa (del log o, si falta, del [**Run Summary**](auditoria.md#run-summary)), su tiempo (del log) y sus tokens (de su `tokens.json`): nuevos, escritura de cache, lectura de cache y salida, como en el [**Run Summary**](auditoria.md#run-summary). Un `tokens.json` de un **Driver** anterior, con toda la entrada en `input`, muestra «sin datos» en los tres de entrada y la salida como está. Los dos **Gates** que corren fuera de un **Attempt**, el que sigue al merge de un ticket y el final antes del PR, tienen su propia fila, sin **Role** ni tokens, con su resultado y, si falló, el target como causa. Los **Attempts** salen de las carpetas de `attempts/resume-<r>/` y de las líneas del log; un dato que falta, o un `tokens.json` en `null`, se muestra como «sin datos». Antes de cada **Attempt** que recibe en su **Brief** lo que devolvió otro **Atomic Agent**, una flecha muestra el pase, y al hacer clic se ve lo que pasó:

- Antes del primer **Attempt** de la ronda de correcciones, el de los **Findings**, por ejemplo «Reviewer → 5 Findings → Implementer», con cada **Finding**, su eje, su archivo y su resumen, del `report.json` del **Reviewer** o, si no se puede leer, del campo `review_findings` del **Run Summary**.
- Antes del **Attempt** que sigue a uno que falló, el **Report** del que falló, campo por campo, si dejó `report.json`.
- Antes del primer **Attempt** de la integración de un ticket, por `conflict` o por el **Gate** en rojo, el **Report** de su implementación.
- Antes del primer **Attempt** del **PR Writer**, los **Behavior Changes** de los commits del **Run**, que vienen de los **Reports** de los **Implementers**, leídos de su `brief.md`.

Lo que no se puede leer se muestra como «sin datos». Arriba va el total del **Run**: el tiempo de reloj del **Run Summary** o, hasta el PR listo, el que va de la primera a la última línea del log, y los tokens. El **Driver** escribe el `tokens.json` de un **Attempt** cuando termina y el **Run Summary** recién al salir, así que el total es la suma de los `tokens.json` de cada **Attempt** terminado, seguida de «hasta ahora» mientras uno corre. Si a alguno le falta, como en una carpeta vieja, es la suma de los tokens de cada **Role** del **Run Summary**. Cada uno de los cuatro números se suma por separado y muestra «sin datos» si a algún **Attempt** o **Role** le falta ese dato, sin tocar los demás. Los números entre varios **Runs** quedan para [`make factory-stats`](estadisticas.md#estadísticas).

El «Gate» de la fila de un **Gate** fuera de un **Attempt** abre una página con el log de cada target de su `gate/`. El número de cada **Attempt** con carpeta abre su página (`/issues/<n>/attempts/<r>/<carpeta>`), con cuatro pestañas: el **Brief** (`brief.md`); el **Report** (`report.json`) campo por campo, o tal cual si no es JSON; el **Gate**, con el log de cada target de `gate/`; y el transcript (`events.jsonl`). El transcript muestra el texto del **Atomic Agent** completo, cada herramienta como una línea plegada que se abre con un clic, con lo que recibió y lo que devolvió, y el razonamiento interno del modelo oculto, con un interruptor para verlo. La página lee el transcript por tramos desde donde quedó, así uno de casi 1 MB se abre sin trabarla, y cada dos segundos agrega al final las líneas nuevas: mientras el **Attempt** corre, el transcript se completa solo. Una línea que el runtime todavía está escribiendo espera a la lectura siguiente. Lo que falta en una pestaña se muestra como «sin datos».

Para saber si el **Driver** tiene el bloqueo, el **Dashboard** abre `driver.lock` en solo lectura, sin crearlo, y lo prueba con `flock` sin esperar. Un **Driver** que arranca justo en ese instante lo encuentra tomado y reintenta durante unos 100 ms, así esa prueba no le saca el bloqueo; si sigue tomado, como cuando ya corre otro **Driver**, avisa en el log y sigue sin él. Un **Run** de un **Driver** anterior al bloqueo se ve interrumpido hasta su próximo **Resume**.

El servidor escucha solo en `127.0.0.1`, en un puerto libre, y no tiene contraseña. Rechaza con `403` todo pedido cuyo `Host` no sea el suyo (`127.0.0.1:<puerto>` o `localhost:<puerto>`) o cuyo `Origin`, si lo trae, no sea su propia página, así otro sitio abierto en el navegador no puede leer lo que muestra.

El estilo es el de la marca Soy Lugo en versión consola de developer: solo modo oscuro, filas compactas y la letra de código del sistema operativo para lo técnico. La paleta está copiada del sistema de diseño v0.1 de la marca en [`dashboard/static/dashboard.css`](../../dashboard/static/dashboard.css), con la nota de dónde sale; Figtree y Bricolage Grotesque van en [`dashboard/static/fonts/`](../../dashboard/static/fonts) con su licencia OFL. La firma del encabezado, el monograma sl y «factory», vive solo en la plantilla `brand` de [`dashboard/templates/page.html`](../../dashboard/templates/page.html).
