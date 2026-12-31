# Motor de evals para los Roles

No construimos un motor que corra los **Roles** sobre casos fijos y puntúe sus **Reports** para comparar prompts, modelos o efforts.

## Por qué queda afuera

La idea era empezar por el **Reviewer**, para saber si una configuración más barata encuentra los mismos problemas. [Los números](../docs/research/evals-de-los-roles.md) no la respaldan:

- **Tarda mucho en pagarse.** Gastar 20 % menos en el review baja un 7 % el costo de un **Run**. Comparar dos configuraciones con cuatro casos y dos repeticiones se recupera en unos 56 **Runs**, sin contar lo que cuesta construir el motor.
- **El Reviewer varía entre una vez y otra.** Con el mismo código y la misma configuración volvió a encontrar 22 de sus 27 **Findings** y trajo 12 nuevos (#69). Una diferencia chica entre dos configuraciones no se distingue de esa variación sin muchas repeticiones, que es lo caro.
- **Alcanzó con algo más chico.** La única comparación que hacía falta, el **Reviewer** con effort `medium` contra `high`, se hizo con un script y reglas fijadas de antemano (#33). `medium` costó 32 % menos, pero encontró 21 de los 39 problemas conocidos y se le pedían 27, así que [sigue `high`](../docs/research/reviewer-con-effort-medium.md).

Tampoco se siembran defectos en el código para tener casos: los 39 problemas conocidos ya sirven para comparar.

## Qué la reabriría

Que haya que comparar otra configuración del **Reviewer**. Que el **Implementer** pase a otro modelo es otra discusión, y está en #89.

## Pedidos anteriores

- #72: «Evals del Reviewer: qué pérdida se acepta y dónde vive el motor»
