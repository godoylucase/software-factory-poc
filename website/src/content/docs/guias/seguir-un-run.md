---
title: Seguir un Run
description: Cómo ver en qué está la factory y cuándo te necesita.
---

Un `Run` puede tardar bastante, y mientras tanto querés saber si avanza o si te está esperando. Para eso está el `Dashboard`, una página que corre en tu máquina:

```bash
make factory-dashboard
```

Se abre en el navegador y se actualiza sola. Solo muestra información: no puede lanzar, frenar ni cambiar nada. Se cierra con `Ctrl+C`.

## Qué significa cada estado

La lista pone arriba lo que te necesita. Los contadores del encabezado la filtran con un clic, y con `/` buscás por título o número.

| Estado | Qué significa | Qué hacés |
| --- | --- | --- |
| necesita respuesta | Un agente te dejó una pregunta. | [Contestarla](/guias/run-frenado/#el-agente-te-hizo-una-pregunta). |
| frenado | Algo impidió seguir. | [Ver la causa](/guias/run-frenado/). |
| interrumpido | El proceso se cortó sin terminar. | Volver a correr el comando. |
| en curso | Está trabajando. | Esperar. |
| listo | El issue tiene `ready-for-agent` y todavía no corrió. | Correrlo cuando quieras. |
| PR listo | El pull request espera tu review. | Revisarlo y mergear. |
| mergeado | Terminó. | Nada. |

Si falta información para saberlo, la fila dice «sin datos».

Al hacer clic en un número de issue ves el detalle: qué hizo cada agente, cuánto tardó, cuántos tokens usó y, si frenó, el próximo paso listo para copiar.

## Sin abrir el Dashboard

- **En la terminal:** el log del `Run` queda en `.factory/issue-<n>/driver.log`.
- **En GitHub:** la factory mantiene en el issue un comentario con el resumen del `Run`, incluido lo que gastó.
