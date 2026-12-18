# Regla de `/to-tickets`

Quien corre `/to-tickets <n>` en un repo cliente de la software factory sigue esta regla, que manda sobre el paso de publicación del skill. El skill de `to-tickets` no se copia ni se edita: cada cliente enlaza este documento desde su `AGENTS.md`, así la regla se actualiza con la factory.

Con GitHub como tracker, `/to-tickets <n>` no publica nada. Escribe el **Breakdown** aprobado en `.factory/issue-<n>/tickets.json` según el schema de `factory/driver/tickets.schema.json` ([acá](../driver/tickets.schema.json)): un objeto con `tickets`, una lista de `{id, title, body, blocked_by}`, donde `id` es un identificador local único (letras, dígitos, `.`, `_` o `-`) y `blocked_by` lista los `id` que lo bloquean, sin ciclos.

Lo que un ticket necesita para construirse está en el repo, o en la rama del **Run**, antes de correr la factory. El ticket lo nombra con una ruta relativa al repo: el preflight rechaza un ticket que nombra una ruta absoluta, o que empieza con `~/`, que existe en el disco y está afuera del checkout, salvo bajo `/tmp`, `/private/tmp`, `/dev` o `/usr`.

Corre en el mismo checkout desde el que el HumanEngineer va a correr `make factory ISSUE=<n>`: un `tickets.json` escrito en otro worktree no existe para el **Driver**.

Los tickets los publica `make factory ISSUE=<n>`, que valida el archivo y crea cada ticket como sub-issue con `ready-for-agent` y sus dependencias nativas. El detalle está en [Breakdown](referencia/implementacion.md#breakdown).
