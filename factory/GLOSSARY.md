# Software Factory

Proceso que lleva un issue `ready-for-agent` hasta un PR listo para review, combinando código determinista con invocaciones de modelo de responsabilidad acotada.

## Lenguaje

**Run**:
Ejecución completa de la factory para un issue `ready-for-agent`, desde el preflight hasta el PR listo para review.
_Evitar_: Execution, corrida, ejecución

**Driver**:
Programa determinista que maneja un **Run**: recorre los tickets, ejecuta los **Stages** y lanza los **Atomic Agents**.
_Evitar_: Orquestador, coordinator

**Breakdown**:
Lista de tickets de un issue padre, con sus dependencias, que el HumanEngineer aprueba antes de que arranque el **Run**. Es opcional: un issue sin Breakdown corre como **Direct Run**.
_Evitar_: Plan, tickets file

**Direct Run**:
**Run** sin **Breakdown**, cuyo único ticket es el propio issue.
_Evitar_: Camino corto, quick mode, single-ticket mode

**Resume**:
Invocación del **Driver** que retoma un **Run** ya empezado; el **Run** sigue siendo uno solo hasta que su PR queda listo para review.
_Evitar_: Re-run, reintento, nueva corrida

**Stage**:
Unidad de trabajo de un **Run** con entrada y salida definidas.
_Evitar_: Step, paso, task, phase

**Deterministic Stage**:
**Stage** que resuelve código sin modelo, porque no tiene ninguna decisión abierta.
_Evitar_: Mechanical stage, automatic stage

**Inferred Stage**:
**Stage** que requiere el juicio de un modelo sobre una intención o sobre código, y que resuelve un **Atomic Agent**.
_Evitar_: AI stage, smart stage

**Mixed Stage**:
**Stage** determinista en el camino feliz que, ante una falla, invoca un **Atomic Agent** y vuelve a verificar el resultado con un **Gate**.
_Evitar_: Hybrid stage

**Operation**:
Trabajo determinista del **Driver**, como crear un worktree, mergear un ticket, pushear la rama o publicar en GitHub, que el log registra con su comienzo, su fin y su duración. Casi todas corren dentro de un **Stage**; el preflight y la publicación del **Run Summary** corren fuera de ellos. Una Operation puede contener otras, como el preflight contiene el fetch de la base y su worktree. Un **Attempt** y un **Gate** no son Operations.
_Evitar_: Step, paso, substep, span

**Atomic Agent**:
Invocación de modelo con una sola responsabilidad de inferencia, que recibe un **Brief** y devuelve un **Report**, sin otro efecto lateral que editar archivos de su worktree.
_Evitar_: Worker, subagent, agente (a secas)

**Role**:
Responsabilidad de inferencia que cumple un **Atomic Agent**: **Implementer**, **Reviewer** o **PR Writer**.
_Evitar_: Persona, tipo de agente

**Implementer**:
**Role** que deja el worktree de un ticket cumpliendo el ticket y con su **Gate** en verde, incluidos los conflictos y las correcciones del review.
_Evitar_: Merger, resolver, fixer

**Reviewer**:
**Role** que revisa los cambios del **Run** contra un punto fijo y devuelve hallazgos, sin editar código.
_Evitar_: Judge, auditor

**PR Writer**:
**Role** que redacta el Summary, la Evidence y el Merge Danger del PR del **Run**.
_Evitar_: Redactor, describer

**Brief**:
Entrada de un **Atomic Agent** que arma el **Driver**: el **Role**, el ticket, el issue padre, los **Acuerdos del triage**, las preguntas del **Implementer** con sus respuestas, la **Failure** a corregir y context pointers al repo. El del **Implementer** y el del **Reviewer** nombran además la ruta de la **Autonomy Policy**, y el del **Reviewer** y el de la corrección del review traen las **Autonomous Decisions** ya registradas en el **Run Ledger**.
_Evitar_: Prompt, contexto, input

**Acuerdos del triage**:
Lo que el triage dejó en los comentarios de un issue: el último comentario con el encabezado «Agent Brief», de un autor con permisos en el repo, y los que le siguen hasta la primera pregunta del **Implementer**. El **Driver** los suma a cada **Brief** en una sección propia. El encabezado «Agent Brief» es el nombre que les da el triage, pero no son un **Brief**: son parte del spec que el **Brief** lleva.
_Evitar_: Agent Brief (para nombrar la sección o lo que contiene), notas de triage

**Report**:
Salida estructurada de un **Atomic Agent**, validada contra el schema de su **Role**, con solo lo que el **Driver** no puede averiguar por su cuenta.
_Evitar_: Outcome, resultado, respuesta

**Attempt**:
Una invocación de un **Atomic Agent** dentro de un **Stage**, seguida del **Gate** que la verifica.
_Evitar_: Retry, intento, iteración

**Failure**:
Lo que un **Attempt** tiene que corregir, de un tipo de una lista cerrada (`gate`, `conflict`, `findings`, `schema`, `side_effect`, `timeout`, `runtime`). Viene del **Attempt** anterior, del merge que hizo el **Driver** antes del primer **Attempt**, o de los **Findings** del **Reviewer**.
_Evitar_: Falla, error, problema

**Gate**:
Control computacional cuyo exit code decide si el **Run** sigue, sin que un modelo lo interprete.
_Evitar_: Check en prosa, validation

**Behavior Change**:
Cambio que declara un **Implementer** y que quien usa la librería nota distinto (firma, error o semántica); alimenta el Merge Danger del PR y el eje Spec del review.
_Evitar_: Breaking change, side effect

**Autonomy Policy**:
Reglas de cada cliente, en su `AUTONOMY.md`, que dicen qué decide solo un **Atomic Agent** durante un **Run** y qué le pregunta al HumanEngineer. No cubre qué PR se mergea sin preguntar.

**Autonomous Decision**:
Decisión que toma un **Implementer** sin preguntar, sobre algo que el spec no fija o para apartarse de un detalle técnico suyo, según la **Autonomy Policy** del cliente. Un **Run** con decisiones de este tipo puede ser un **Autonomous Run**.
_Evitar_: Implementation Decision, supuesto, ambigüedad resuelta

**Finding**:
Observación de un **Reviewer** sobre el eje Standards o el eje Spec, que un **Implementer** corrige.
_Evitar_: Issue, comentario, hallazgo menor

**Intervention**:
Acción del HumanEngineer que un **Run** necesitó para llegar al merge: un **Resume**, sea cual sea la causa que lo hizo necesario, una pregunta abierta contestada (junto con el **Resume** que le sigue, es una sola), un commit propio en la rama del PR o el cierre del PR sin mergear. Aprobar el **Breakdown**, mergear y traer la base a la rama del PR sin conflictos no son Interventions. Tampoco lo es un arranque que frena en el preflight, ni lo que el HumanEngineer corrige para volver a arrancar.
_Evitar_: Ayuda, override, toque humano

**Autonomous Run**:
**Run** cuyo PR se mergeó sin ninguna **Intervention**. Un **Run** cuyo PR se cerró sin mergear, o cuyo issue se cerró sin PR, no es autónomo. Uno que todavía no terminó, o sin datos de lo que pasó, no se cuenta ni como autónomo ni como no autónomo.
_Evitar_: Run exitoso, Run limpio

**Run Summary**:
Registro de un **Run** que el **Driver** publica en su issue y actualiza en cada salida, con lo que pasó en los **Attempts**, lo que gastó, las preguntas del **Implementer** y las **Autonomous Decisions**, copiadas del **Run Ledger**.
_Evitar_: Métricas, reporte del Run, log

**Run Ledger**:
Registro de lo que hizo un **Run** en los commits del **Driver** sobre la rama del **Run**: el asunto `Refs #<x>` y los trailers `Factory-Run`, `Factory-Review`, `Behavior-Change`, `Autonomous-Decision-Count` y `Autonomous-Decision`, que llevan las **Autonomous Decisions**. Es de donde el **Resume** recalcula el **Run** y de donde el PR copia las decisiones, sin estado propio fuera de git.
_Evitar_: Historial, estado del Run, log de commits

**Dashboard**:
Página web local que muestra el estado de los **Runs** a partir de lo que dejan el **Driver** y GitHub, sin ejecutar acciones ni escribir en ningún lado.
_Evitar_: panel, tablero, monitor

**Retro**:
Revisión que hace el HumanEngineer de un **Run** no autónomo, o de un lote de **Runs**, para proponer cambios al entorno de la factory o del cliente, nunca al código que produjo el **Run**.
_Evitar_: Postmortem, retrospectiva, review del Run
