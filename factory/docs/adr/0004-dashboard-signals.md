# Señales del Driver para el Dashboard: el bloqueo y las líneas del Gate solo informan

Deja sin efecto el «No hay dashboard» que decidió [#57](https://github.com/godoylucase/event-handlers/issues/57). El resto de la medición de la decisión 11 del [ADR 0001](0001-deterministic-driver-and-atomic-agents.md) sigue vigente, incluido que los números entre varios **Runs** quedan para `make factory-stats`.

Mientras un **Run** avanza, lo que dice en qué anda está repartido entre la terminal, `driver.log`, las carpetas de cada **Attempt** y GitHub. Dos preguntas ni siquiera tenían respuesta exacta. Si el **Driver** muere de golpe, `driver.log` queda igual que si siguiera trabajando, así que no se sabe si el **Run** sigue vivo. Y el log marca el principio y el fin de cada **Attempt**, pero el **Gate** corre en el medio sin dejar rastro hasta que termina, así que un **Gate** lento se confunde con un **Atomic Agent** colgado. Decidimos ([#143](https://github.com/godoylucase/event-handlers/issues/143)) que haya un **Dashboard** local que lo junte todo, y que el **Driver** sume las dos señales que le faltan.

## Decisión

1. **Hay Dashboard.** Es un programa aparte del **Driver**, dentro de `factory/`, que solo mira: lee `.factory/` de los worktrees del repo, git y GitHub, y no escribe en ningún lado.
2. **Señal de vida.** Mientras corre, el **Driver** mantiene tomado `.factory/issue-<n>/driver.lock` con `flock`. El sistema operativo lo suelta si el proceso muere, aunque lo maten con `SIGKILL`. Quien no puede tomarlo sin esperar sabe que el **Run** está vivo.
3. **El Gate en el log.** El **Driver** escribe una línea `INFO` cuando empieza cada **Gate** del ticket y otra cuando termina, con los atributos de las líneas del **Attempt** (**Stage**, **Role**, ticket, **Attempt** y **Resume**). La del final lleva el resultado. Valen para el **Gate** de cada **Attempt**, el que corre después del merge de un ticket y el final del PR; los dos últimos no son de un **Attempt** y llevan `attempt=0`.
4. **Las dos señales solo informan.** Como `driver.log` (decisión 5 del ADR 0001: lo que queda en `.factory/` es auditoría), el **Driver** nunca las lee para decidir. El bloqueo no impide lanzar otro **Driver**, y si no se puede crear o tomar después de reintentar unos 100 ms (lo que dura la prueba de quien mira `.factory/`), el **Driver** avisa en el log y el **Run** da el mismo resultado.

## Por qué

- **Saber si esperar.** Sin una señal de vida, el HumanEngineer espera a un proceso que ya murió o mata uno que seguía trabajando. Un archivo con el PID no alcanza: el PID se reusa y el archivo queda si el proceso muere de golpe. El bloqueo lo suelta el sistema operativo.
- **No confundir un Gate lento con un Atomic Agent colgado.** Las dos líneas parten el tiempo de un **Attempt** entre el **Atomic Agent** y el **Gate**.
- **Que el Driver siga sin estado propio.** Si el **Driver** usara el bloqueo para decidir, por ejemplo para negarse a arrancar, un bloqueo que no se puede crear frenaría un **Run** por algo ajeno al spec, y el **Resume** dependería de `.factory/`.

## Opciones consideradas

| Opción | Por qué se descartó |
| --- | --- |
| Seguir sin **Dashboard**, como decidió #57 | Con un **Breakdown**, varios **Atomic Agents** trabajan a la vez y seguirlos a mano exige abrir y cruzar varios archivos. |
| Un archivo con el PID del **Driver** | El PID se reusa, y el archivo queda si el proceso muere de golpe: un **Run** interrumpido se vería vivo. |
| Usar el bloqueo para impedir dos **Drivers** del mismo issue | Convierte una señal en un **Gate**, y el **Driver** pasaría a decidir con algo de `.factory/`. |
| Que el **Dashboard** escriba su propio estado | Sería una base de datos que se desincroniza de GitHub y git, que es lo que el ADR 0001 evitó. |

## Consecuencias

- **Un Run de un Driver anterior no tiene bloqueo** y se ve interrumpido aunque siga corriendo, hasta su próximo **Resume**.
- **Sin `flock` no hay señal de vida.** En un sistema operativo sin `flock`, el **Driver** avisa y sigue, y el **Run** se ve interrumpido.
- **Un segundo Driver del mismo issue no toma el bloqueo**: avisa y sigue, y el bloqueo dice vivo mientras corra el primero.
- **Las líneas del log son un contrato con el Dashboard.** El **Driver** exporta los mensajes del log, los nombres de los archivos y carpetas de `.factory/`, la rama del **Run** y la marca del **Run Summary** en `driver/signals.go`, y el **Dashboard** los lee desde ahí: el compilador los mantiene iguales. Lo que no está ahí, como los atributos de las líneas y el texto de cada causa de freno, sigue siendo texto: cambiarlo obliga a cambiar el **Dashboard** en el mismo PR.

## Actualización

[#159](https://github.com/godoylucase/event-handlers/issues/159) suma el JSON del **Run Summary** a lo que el **Dashboard** lee a través de `driver`. El **Driver** exporta su schema, `RunSummary`, con los tipos de sus valores y sus constantes (el resultado de un **Attempt**, `Outcome`, y las causas, `FailureCause` y `ExitCause`), y un único decodificador, `ParseRunSummary`, que usan el propio **Driver**, sus tests y el **Dashboard**. Un cambio en el JSON del **Run Summary** cambia al **Dashboard** en el mismo PR, y el compilador lo detecta. Un comentario que `ParseRunSummary` no puede leer, por ejemplo uno sin `mode` o sin `started_at`, el **Dashboard** lo muestra como un issue sin **Run Summary**.

El [ADR 0007](0007-live-dashboard.md) pasa `driver.log` a JSON con un schema exportado, suma las **Operations** al log y hace que el **Dashboard** empuje los cambios en lugar de releer todo.
