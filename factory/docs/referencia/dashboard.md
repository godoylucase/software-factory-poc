# Dashboard

Desde la raíz del repo:

```bash
make factory-dashboard
```

Abre el **Dashboard**, una página local con los **Runs** que hay en la `.factory/` de cada worktree del repo, así un **Run** lanzado desde otro worktree también aparece. Es un programa aparte del **Driver** ([`cmd/dashboard`](../../cmd/dashboard)), con la página (HTML, CSS y JavaScript simples, las fuentes y el monograma) incluida en el binario: corre desde el código fuente con `go run`, sin paso de compilación ni Node. Como los otros targets de [`factory.mk`](../../factory.mk), necesita Go y, si falta, lo dice. La dirección sale en la terminal, el navegador la abre solo cuando el sistema sabe cómo (`open` en macOS, `xdg-open` en Linux) y `Ctrl+C` lo cierra. No forma parte de `make check`.

Solo mira: no lanza ni frena **Runs**, no cambia etiquetas ni escribe en GitHub, y no escribe en ningún lado, ni siquiera en `.factory/`. Relee `.factory/` cada vez que la página pide la lista, y la página la pide solo cuando algo cambió: el servidor le avisa con Server-Sent Events ([ADR 0007](../adr/0007-live-dashboard.md)). Mientras haya una página abierta, cada unos 500 ms el servidor mira el tamaño y la fecha de modificación de los archivos de la carpeta de cada **Run** en la `.factory/` de cada worktree (`driver.log`, `tickets.json` y los de `attempts/`, sin leerlos ni entrar a sus worktrees) y prueba su bloqueo; la lista de worktrees la vuelve a pedir a `git` cada unos 5 s. Cada página escucha su endpoint `text/event-stream`, que solo dice qué cambió: la lista (`/events`, evento `runs`), el detalle de un issue (`/issues/<n>/events`, evento `detail`) o el transcript de un **Attempt** (`/issues/<n>/attempts/<r>/<carpeta>/events`, evento `transcript`). La página pide esa parte a los mismos endpoints de siempre. La lista cambia cuando aparece o desaparece la carpeta de un **Run** o cambian su `driver.log` o su bloqueo; el detalle de un issue, con cualquiera de esos archivos de su carpeta; el transcript, con su `events.jsonl`. Una consulta a GitHub que cambia lo que dice, o su error, también avisa a la página que lo muestra. Si se corta la conexión, el navegador se reconecta solo (`EventSource`), y en cada conexión, la primera incluida, la página pide todo una vez. Nunca hay más de un pedido a la vez: si llega un aviso mientras uno va, se pide de nuevo cuando vuelve, y el botón «Consultar GitHub» también espera su turno, así una respuesta vieja nunca pisa una nueva. Para el estado de cada issue lee `driver.log` desde el final, solo hasta su última línea con el formato del log, no el archivo entero. Lee el log solo con el decodificador del **Driver** (`ParseLogLine`, ver [Log](uso.md#log)), que entiende cada línea en el formato que tenga: JSON o el texto de un **Driver** anterior. Un `driver.log` que acumula los dos formatos entre **Resumes** se lee entero y da los mismos estados; lo que una línea en texto no tiene, como las **Operations**, se muestra como «sin datos».

Los worktrees salen de `git worktree list`, sin config: da lo mismo desde cuál se abra. Si `git` no los puede listar, el **Dashboard** lee solo la `.factory/` del checkout. Un worktree sin `.factory/`, o que ya no existe en el disco, no aporta filas y no rompe la lista.

También lee GitHub con `gh`, en el repo y la rama base de `factory.json`, igual que el **Driver** y `factory-doctor`. Lo consulta en segundo plano: la lista y el detalle de cada issue tienen cada uno su propia goroutine, que arranca con el primer pedido de esa página y desde ahí consulta GitHub una vez por minuto, aunque la página ya no esté abierta, hasta que se cierra el **Dashboard**. Cada consulta hace hasta 4 llamadas a `gh` a la vez, y ningún pedido de la página espera a GitHub: cada uno muestra lo último que hay. Por eso la primera carga muestra solo lo local con «consultando GitHub…», y las filas y los estados que dependen de GitHub aparecen en la consulta siguiente, cuando GitHub respondió. El botón «Consultar GitHub» sí espera: consulta en el momento y trae el dato nuevo. Si una llamada a `gh` falla, la lista sigue con lo local y con el último dato que tenía de GitHub, y dice el error y de cuándo es ese dato. Si falta `factory.json` o el **Driver** lo rechazaría, la página muestra solo lo local y sugiere `make factory-doctor`.

Hay una fila por issue con carpeta `issue-<n>` en alguna `.factory/`, con el issue, el estado de su **Run**, su título en GitHub, el mensaje de la última línea de `driver.log`, el worktree, hace cuánto fue esa línea y el link al PR, si GitHub tiene uno. El título se le pide a `gh` una sola vez por issue, en la misma consulta que el resto; si falla, la fila sigue sin él y se vuelve a pedir en la siguiente. Si el issue tiene carpeta en varios worktrees, la fila muestra el que tiene el **Run** en curso o, si no hay ninguno, el de actividad más reciente, con `+<cantidad>` de los otros, que quedan en un selector dentro del detalle. Se suma una fila por cada issue abierto con `ready-for-agent` o `needs-info` que todavía no tiene carpeta, con «sin carpeta» en la columna del worktree, salvo los sub-issues de un **Run** con **Breakdown** de la lista: esos tickets se ven en el detalle de su issue. El estado sale del [bloqueo y del log](uso.md#log) y de GitHub:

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

El PR de la rama `factory/issue-<n>` es el más reciente contra la rama base que no viene de un fork: uno abierto desde un fork no cuenta, aunque su rama se llame igual, y si solo hay PRs de forks la fila no muestra ninguno.

La lista va por urgencia, en el orden de la tabla: primero lo que necesita al HumanEngineer (necesita respuesta, frenado e interrumpido), después lo que corre, lo que espera y al final lo terminado. Dentro de un mismo estado, primero el de actividad más reciente. Una carpeta vieja, o a la que le faltan archivos, aparece con «sin datos» en lo que falte, y una que no se puede leer no rompe la página.

Arriba de la lista, cinco contadores agrupan los estados por lo que le piden al HumanEngineer, y un clic en uno filtra la lista (otro clic saca el filtro):

| Contador | Estados |
| --- | --- |
| Te necesitan | necesita respuesta, frenado, interrumpido |
| Trabajando | en curso |
| Para revisar | PR listo |
| En espera | listo, sin datos |
| Terminados | mergeado |

El buscador filtra por cualquier texto de la fila, sin distinguir mayúsculas ni tildes, y se suma al contador elegido. `/` lleva al buscador, `Esc` lo limpia y las flechas recorren las filas. El filtro dura mientras la pestaña esté abierta, y el título de la pestaña lleva entre paréntesis cuántos **Runs** necesitan al HumanEngineer. El encabezado dice si la página está «En vivo» o perdió la conexión. Cada cambio se aplica en el lugar: conserva el foco, el scroll y lo que estaba desplegado.

El número de cada fila abre el detalle del issue: ver [Detalle de un Run](dashboard-detalle.md).

Para saber si el **Driver** tiene el bloqueo, el **Dashboard** abre `driver.lock` en solo lectura, sin crearlo, y lo prueba con `flock` sin esperar. Un **Driver** que arranca justo en ese instante lo encuentra tomado y reintenta durante unos 100 ms, así esa prueba no le saca el bloqueo; si sigue tomado, como cuando ya corre otro **Driver**, avisa en el log y sigue sin él. Un **Run** de un **Driver** anterior al bloqueo se ve interrumpido hasta su próximo **Resume**.

El servidor escucha solo en `127.0.0.1`, en un puerto libre, y no tiene contraseña. Rechaza con `403` todo pedido cuyo `Host` no sea el suyo (`127.0.0.1:<puerto>` o `localhost:<puerto>`) o cuyo `Origin`, si lo trae, no sea su propia página, así otro sitio abierto en el navegador no puede leer lo que muestra. Vale también para los endpoints de los avisos.

El estilo es el de la marca Soy Lugo llevado a una interfaz de producto: solo modo oscuro, y la letra de código del sistema operativo para lo técnico. El color dice de quién es el turno: lima, la factory está trabajando; violeta, le toca al HumanEngineer; coral, algo falló o frenó; gris, no hay nada que hacer. Nunca va solo: siempre lo acompaña un texto. La página se adapta al ancho de un teléfono y respeta la preferencia del sistema de reducir el movimiento. La paleta está copiada del sistema de diseño v0.1 de la marca en [`dashboard/static/dashboard.css`](../../dashboard/static/dashboard.css), con la nota de dónde sale; Figtree y Bricolage Grotesque van en [`dashboard/static/fonts/`](../../dashboard/static/fonts) con su licencia OFL. La firma del encabezado, el monograma sl y «factory», vive solo en la plantilla `brand` de [`dashboard/templates/page.html`](../../dashboard/templates/page.html).
