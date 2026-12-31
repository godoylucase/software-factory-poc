# Estadísticas

Desde la raíz del repo:

```bash
make factory-stats
make factory-stats SINCE=2026-12-08
```

Junta los números de varios **Runs**, que el **Dashboard** muestra de a uno: qué parte de los **Runs** terminados fueron **Autonomous Runs**, qué **Interventions** necesitaron los otros, cuántos tokens cuesta cada PR mergeado, cuánto se esperó al HumanEngineer y cuántas **Autonomous Decisions** tomó cada **Run**. Es un programa aparte del **Driver** ([`cmd/stats`](../../cmd/stats)) que corre desde el código fuente con `go run`; como los otros targets de [`factory.mk`](../../factory.mk), necesita Go y, si falta, lo dice. Lee GitHub con `gh`, en el repo de `factory.json`, y git del checkout desde el que corre. No escribe ni en GitHub ni en las ramas o refs de git: su única escritura es su [caché](#caché), en `.factory/stats/`. No forma parte de `make check`.

Un **Run** es un issue con un comentario que lleva el marcador del [**Run Summary**](auditoria.md#run-summary) (`<!-- factory:run-summary -->`) al principio, de un autor que GitHub informa como `OWNER`, `MEMBER` o `COLLABORATOR`; si tiene más de uno, vale el primero. Uno de otro autor, o con el marcador en el medio, no cuenta, ni tapa al verdadero aunque sea anterior. Su PR es el de la rama del **Run** (`factory/issue-<n>`), en cualquier estado y contra cualquier base; si hay varios, el más reciente. Un PR abierto desde un fork no cuenta, aunque su rama se llame igual: si solo hay PRs de forks, el **Run** no tiene PR. Cada **Run** queda en uno de tres estados:

| Estado | Cuándo |
| --- | --- |
| sin datos | el JSON del **Run Summary** no se puede leer, el **Run Summary** no registra ninguna salida aunque su PR esté mergeado o cerrado, o no se puede leer su PR, sus commits o su issue. |
| en curso | su PR sigue abierto, o no tiene PR y su issue sigue abierto. |
| terminado | su PR se mergeó o se cerró sin mergear, o su issue se cerró sin PR. |

Las **Interventions** de un **Run** terminado son:

- **Cada Resume** del **Run Summary**. Su tipo es la causa de la salida que lo precede (`open_question`, `blocked`, `gate`, `schema`, etc.): el **Resume** `k` sigue a la salida `k` del arranque anterior. Si no hay una salida registrada antes, el tipo es «causa sin registrar». Una pregunta abierta y el **Resume** que la sigue son una sola **Intervention**, del tipo `open_question`: tres preguntas con sus tres **Resumes** son tres.
- **Cada commit propio** de la rama del PR, del tipo «commit propio»: un commit sin el trailer `Factory-Run:` es de alguien que no es el **Driver**. La excepción es traer la base sin conflictos, que no corrige nada de lo que hizo el **Run**. Un merge trae la base si su segundo padre no es uno de los commits del PR, que son los que no están en la base; un merge sin conflictos de otra rama cuenta. Para saber si un merge tuvo conflictos, el comando rehace el merge de sus dos padres con `git merge-tree --write-tree` y compara el árbol con el del commit: si son iguales, el merge no cuenta; si difieren, porque se resolvió un conflicto o se cambió algo más, cuenta. Los commits del PR son los que GitHub lista para el PR, y git los trae de `refs/pull/<n>/head` de `origin`, porque la rama puede estar borrada; ese fetch no escribe ninguna ref, ni siquiera `FETCH_HEAD`. Si el merge no se puede rehacer, porque git no tiene sus commits, cuenta igual: la lista lo marca «sin verificar» y suma un aviso.
- **El PR cerrado sin mergear**, del tipo «PR cerrado sin mergear».
- **El issue cerrado sin PR**, del tipo «issue cerrado sin PR».

Un arranque que frena en el [preflight](preflight.md) no es una **Intervention**, ni lo que el HumanEngineer corrige para volver a arrancar: el preflight frena antes de leer el **Run Summary**, así que ese arranque no registra una salida ni un **Resume**.

Un **Run** terminado es un **Autonomous Run** si su PR se mergeó y no tiene ninguna **Intervention**.

El costo por PR mergeado se calcula por runtime y por modelo, con las filas de la tabla de tokens del **Run Summary**. Para cada runtime y modelo suma los tokens de todos los **Runs** que lo usaron, en cualquier estado (también los en curso, los que no se mergearon y los **Attempts** fallidos, porque también se pagan), y divide la suma por la cantidad de esos **Runs** con su PR mergeado, redondeando al token. Los tokens nuevos, la escritura de cache, la lectura de cache y la salida van por separado, como en el **Run Summary**, porque se cobran distinto; no hay USD. Si ningún **Run** de un runtime y modelo tiene su PR mergeado, la fila lo dice en vez de dividir. Un **Run** con algún campo de tokens en `null`, o con un **Run Summary** de antes de que se separara el cache (que solo tiene `input`), queda fuera del costo, en la suma y en la cantidad de PRs, pero sigue contando para el porcentaje. Un **Run** cuyo PR no se puede leer queda sin datos, pero sus tokens suman, como los de un PR que no se mergeó.

La espera al HumanEngineer de un **Run** terminado es la suma, entre cada salida y el arranque siguiente, del tiempo que pasó: sale del `exited_at` de cada salida y del `started_at` de la siguiente, en el [**Run Summary**](auditoria.md#run-summary). No se guarda en el **Run Summary**: se calcula cada vez. Un **Run** de un solo arranque esperó 0. Si a alguna salida le falta una de las dos horas, como en un **Run Summary** de un **Driver** anterior, o si algún arranque no registró su salida (hay menos salidas que **Resumes** más uno), la espera de ese **Run** es desconocida y no suma al total. La salida lo dice con el motivo: que el **Run Summary** no registra la hora de cada arranque y de cada salida, o que algún arranque no registró su salida, con cuántas salidas hay para cuántos arranques, porque entonces no se sabe qué salida va con qué arranque.

Las **Autonomous Decisions** de un **Run** terminado son la cantidad que lista `decisions` en su [**Run Summary**](auditoria.md#autonomous-decisions), para elegir qué **Runs** mirar en la **Retro**. Un **Run Summary** que no las registró, como el de un **Driver** anterior, las tiene en «desconocida», no en cero.

Imprime, en este orden:

1. Los **Autonomous Runs** sobre los **Runs** terminados, con el porcentaje. Los **Runs** en curso y sin datos no entran en el porcentaje: van aparte, con su cantidad.
2. Las **Interventions** de los **Runs** terminados, contadas por tipo, de la más frecuente a la menos.
3. La tabla del costo por PR mergeado, con una fila por runtime y modelo y la cantidad de PRs mergeados de cada una.
4. La espera al HumanEngineer: el total de los **Runs** terminados con la espera conocida, y la de cada **Run** terminado, por número de issue, o «desconocida» con el motivo.
5. Las **Autonomous Decisions** de cada **Run** terminado, por número de issue: su cantidad, o «desconocida» si su **Run Summary** no las registra.
6. Cada **Run** terminado que no es autónomo, por número de issue, con su PR y cada **Intervention** con su tipo, para elegir qué mirar en la **Retro**.
7. Los avisos: primero cada **Run** sin datos, con el motivo; después cuántos **Runs** quedaron fuera del costo y cuáles, con el motivo; y al final cada merge sin verificar, con lo que dijo git.

Con `SINCE=<AAAA-MM-DD>` entran solo los **Runs** que empezaron ese día o después, en UTC como el `started_at` del **Run Summary**, así el resultado no depende de la zona horaria de la máquina; sin `SINCE` entran todos. Un **Run Summary** ilegible no dice cuándo empezó, así que entra siempre, como sin datos. Un `SINCE` con otro formato frena con el mensaje de uso, sin consultar GitHub.

La medición nunca frena por un **Run**: un **Run Summary** ilegible, un PR, sus commits o un issue que no se pueden leer, o un merge que no se puede rehacer, suman un aviso y el comando sigue con el resto. Solo falla si no puede listar los comentarios del repo.

## Caché

Casi todo el tiempo del comando es esperar a `gh`, y lo que crece con cada **Run** es lo que se pide por cada uno: su PR, su issue y los commits del PR. Por eso guarda en `.factory/stats/cache.json`, del checkout desde el que corre, lo que leyó de GitHub y de git para cada **Run** con el PR mergeado, que ya no cambia: el número del PR y sus commits propios. La clave es el id y el `updated_at` de su comentario de **Run Summary**; lo demás (las **Interventions** de los **Resumes**, el costo, la espera y las **Autonomous Decisions**) sale del **Run Summary** en cada corrida, así que una caché escrita antes de que se contaran las decisiones sirve igual.

- **Lo que puede cambiar se mide siempre.** Un **Run** en curso, sin datos, cerrado sin mergear o con el issue cerrado sin PR se vuelve a medir en cada corrida; cuando su PR se mergea, la corrida siguiente lo guarda.
- **Un Run Summary actualizado se vuelve a medir.** Si el `updated_at` de su comentario cambió, el **Run** se mide de nuevo desde GitHub.
- **Una medición con avisos no se guarda**, como la de un merge sin verificar: se repite en cada corrida.
- **Borrarla no cambia ningún número.** La corrida siguiente la reconstruye desde GitHub. `SINCE` filtra igual con caché que sin ella.
- **Una caché que no sirve no frena.** Si está rota, es de otra versión de formato o no se puede leer o escribir, el comando mide todo desde GitHub, con la misma salida que sin caché, y avisa en stderr.
