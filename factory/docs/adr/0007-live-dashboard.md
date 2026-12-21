# El Dashboard en vivo: driver.log en JSON, Operations y cambios empujados

Actualiza el [ADR 0004](0004-dashboard-signals.md). El **Dashboard** ya junta los **Runs**, sus logs y sus transcripts, pero no alcanza para seguir un **Run** en vivo, por tres motivos:

- **Es lento.** La primera carga y cada minuto después esperan unas 20 llamadas a `gh` en serie, y cada dos segundos vuelve a leer de cero todos los `driver.log` y lanza varios `git`.
- **El log no dice qué hace el Driver entre un Attempt y otro.** Registra el comienzo y el fin de cada **Attempt** y de cada **Gate**, pero no lo que hace el **Driver** en el medio: crear worktrees, mergear, pushear, publicar.
- **El log es texto.** El **Dashboard** lo parsea a mano, y sus atributos no están en ningún contrato.

Decidimos que el **Dashboard** se entere de los cambios en lugar de releer todo, y que el **Driver** deje un log que se pueda leer sin adivinar.

## Decisión

1. **`driver.log` pasa a JSON.** La terminal sigue en texto, con las mismas líneas. El **Driver** exporta en `driver` el schema de una línea, con sus atributos y sus mensajes, y un único decodificador que lee cada línea en el formato que tenga, JSON o el texto de un **Driver** anterior. Un mismo archivo puede tener los dos formatos, porque el log se acumula entre **Resumes**. El **Driver** sigue sin leerlo nunca para decidir.
2. **El log registra cada Operation.** Cada **Operation** escribe una línea cuando empieza y otra cuando termina, con su duración y su resultado y con los atributos del **Stage** en el que corre. La lista de **Operations** es cerrada y está exportada en `driver/signals.go`. No es cada llamada a `git` o `gh`: es lo que le dice algo al HumanEngineer. Lo que esa regla deja abierto se resuelve así:
   - **Fuera de un Stage.** El preflight y la publicación del **Run Summary** son **Operations** aunque no corran en un **Stage**, y el preflight contiene las suyas (el fetch de la base y su worktree). Llevan el issue como `ticket`. La del **Run Summary** lleva su `resume`; las del preflight no, porque corren antes de que el **Driver** sepa qué **Resume** es, y el **Dashboard** las ubica en el **Resume** de su arranque.
   - **Resultado.** Una **Operation** termina con `ok`, con `error` si falló (aunque el **Run** siga, como un **Run Summary** que no se pudo publicar o un worktree del preflight que no se pudo borrar) o con `failed` y `cause=conflict` si es el merge de un ticket que dejó conflictos: el merge se hizo, pero dejó la **Failure** `conflict` para el **Implementer**.
   - **Publicar un ticket.** `publish_ticket` es cada escritura en GitHub de un ticket del **Breakdown**: crear su sub-issue y, una vez creados todos, marcar sus bloqueos, en dos **Operations**. Lleva el issue como `ticket`, porque el número del sub-issue no existe hasta que GitHub lo crea. El comentario que marca el **Breakdown** como publicado no es una **Operation**.
3. **El Dashboard empuja los cambios con Server-Sent Events.** El servidor mira el tamaño y la fecha de los archivos de `.factory/` cada unos 500 ms y manda un aviso de qué cambió: la lista, el detalle de un issue o el transcript de un **Attempt**. La página pide esa parte a los mismos endpoints de hoy, que siguen armando el HTML. No hay WebSocket ni `fsnotify`.
4. **GitHub nunca bloquea un pedido.** Una goroutine refresca GitHub en segundo plano, con las llamadas en paralelo, y cada pedido lee lo último que tiene. Sigue sin haber estado fuera de la memoria del proceso.
5. **Las métricas del Attempt en curso salen del transcript.** Mientras un **Attempt** corre, el **Dashboard** saca de `events.jsonl` sus turnos y sus tokens de entrada (nuevos, escritura de cache y lectura de cache). El stream repite el mismo `usage` en cada bloque de un mensaje, así que se cuenta uno solo por `message.id`. Los tokens de salida quedan en «sin datos», porque el stream no los informa completos hasta el final. Cuando aparece `tokens.json`, mandan sus cuatro números.
6. **`factory-stats` tiene una caché que se puede borrar.** Guarda en `.factory/stats/` la medición de cada **Run** con el PR mergeado, que ya no puede cambiar, indexada por el id y el `updated_at` de su comentario de **Run Summary**. Un **Run** en curso, sin datos o cerrado sin mergear se mide en cada corrida, como antes. Borrarla no cambia ningún número: el próximo `factory-stats` la reconstruye desde GitHub. El **Dashboard** sigue sin escribir en ningún lado.

## Por qué

- **Seguir un Run en vivo no puede costar más que el Run.** Releer todo cada dos segundos crece con cada **Run** y cada **Attempt**. Avisar solo cuando algo cambió no crece.
- **Un log en JSON es un contrato que cuida el compilador.** Es lo mismo que ya pasa con `RunSummary` y `ParseRunSummary`. Con texto, cambiar un atributo rompe al **Dashboard** en silencio.
- **Las Operations explican el tiempo que no es de un Attempt.** Sin ellas, un push o un merge lentos no se distinguen de un **Driver** colgado. Es el mismo problema que el ADR 0004 resolvió para el **Gate**.
- **La caché no es estado propio.** Lo que el ADR 0001 evitó es una base que se desincroniza de GitHub y de git. Una caché que se reconstruye entera desde GitHub no decide nada y no puede contradecirlo.

## Opciones consideradas

| Opción | Por qué se descartó |
| --- | --- |
| Seguir consultando cada 2 s, pero más barato | Sigue pidiendo aunque nada cambie, y cada pestaña abierta multiplica el costo. |
| WebSocket | El **Dashboard** solo mira: no necesita un canal de ida y vuelta, y SSE va en `net/http` sin librerías. |
| `fsnotify` | Suma una dependencia con comportamientos distintos en cada sistema operativo, para un archivo que basta con mirar cada medio segundo. |
| Empujar el HTML o JSON en el evento | Obliga a duplicar el render o a reescribirlo en JavaScript. Con un aviso, los endpoints y sus tests quedan como están. |
| Registrar cada llamada a `git` y `gh` | Llena el log de operaciones que no le dicen nada al HumanEngineer, y la lista deja de ser un contrato. |
| `driver.log` en texto con más atributos | El **Dashboard** seguiría parseando a mano un formato sin schema. |
| Guardar las métricas en una base propia | Se desincroniza de GitHub, que es la fuente de verdad del **Run Summary**. |

## Consecuencias

- **Leer `driver.log` a mano pasa a ser con `jq`.** La terminal del **Driver** sigue en texto.
- **Las Operations son contrato.** Sumar, quitar o renombrar una **Operation** cambia `driver/signals.go`, y el **Dashboard** cambia en el mismo PR.
- **Un `driver.log` mezclado se lee entero.** Las líneas en texto de un **Driver** anterior no tienen **Operations** ni los atributos nuevos, y lo que falta se muestra como «sin datos».
- **Un Run de un Driver anterior no tiene Operations** hasta su próximo **Resume**.
- **La caché de `factory-stats` es la primera escritura de una herramienta de medición.** Escribe solo en `.factory/stats/`, nunca en GitHub ni en git, y se puede borrar en cualquier momento.
