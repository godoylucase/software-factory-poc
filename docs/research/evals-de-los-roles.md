# Evals de los Roles

## La pregunta

¿Le sirven evals a la factory, para qué **Role** conviene empezar y cuánto cuestan? Un eval acá es correr un **Role** sobre casos fijos y puntuar su **Report**, para saber si un cambio de prompt, de modelo o de effort lo mejora o lo empeora.

## Qué se decidió después

El 2026-12-27, en [#72](https://github.com/godoylucase/software-factory-poc/issues/72): **no se construye un motor de evals.** Bajar un 20 % el costo del review ahorra un 7 % de un **Run**, y comparar dos configs con un motor tardaría unos 56 **Runs** en pagarse. Tampoco se siembran defectos ni se agrega «Eval» al glosario.

- **El ruido, medido en [#69](https://github.com/godoylucase/software-factory-poc/issues/69):** el **Reviewer** volvió a encontrar 22 de sus 27 **Findings** y trajo 12 nuevos.
- **La única prueba que se hizo** es [el Reviewer con effort medium](reviewer-con-effort-medium.md), con reglas fijadas de antemano. No pasó: sigue `high`.
- **Si hay que comparar otra config del Reviewer**, se vuelve a discutir el motor.

Lo que sigue es la investigación original, que recomendaba construirlo.

## Fuentes y fecha

Consultadas el 2026-12-24.

- **Los Runs**: los **Run Summaries** de los 13 **Runs** terminados, los comentarios de **Findings** de sus PRs y los commits de `refs/pull/<n>/head`.
- **La factory**: `factory/driver/review.go`, `factory/driver/brief.go`, `factory/claudecli/claudecli.go` y `factory/roles/`.
- **Issues**: [#26](https://github.com/godoylucase/software-factory-poc/issues/26), [#33](https://github.com/godoylucase/software-factory-poc/issues/33) y [#34](https://github.com/godoylucase/software-factory-poc/issues/34).
- **Guía de Anthropic**: los principios de diseño de [«Define success criteria and build evaluations»](https://platform.claude.com/docs/en/test-and-evaluate/develop-tests). No se leyó la página entera.
- **`claude plugin eval`**: solo su `--help`, en Claude Code 2.1.347.

**Verificado:** los datos de los **Runs** y que los commits se pueden recuperar. **Sin verificar:** no se corrió ningún eval; el ruido del **Reviewer** y los costos de repetirlo son estimaciones.

## Qué falta hoy

`make factory-stats` mide **Runs** reales. Dice si la factory va mejor o peor, pero no por qué: cada **Run** es un issue distinto. #26 ya chocó con eso: el Run #29 costó 11 % menos que el #16 «pero son issues distintos, así que la diferencia no prueba un ahorro». #33 y #34 piden comparar los mismos **Findings** antes y después de un cambio, y ninguno se puede cerrar sin repetir un mismo caso.

Los tests del **Driver** usan un runtime falso: comprueban el flujo, no lo que contesta el modelo.

## Por qué Role empezar

| **Role** | Qué se puede puntuar | Costo | ¿Primero? |
| --- | --- | --- | --- |
| **Reviewer** | **Findings** con eje, archivo y línea, contra una lista conocida | Medio | Sí: es de solo lectura, tiene casos y tres issues que lo esperan |
| **Implementer** | **Gate** verde y **Findings** del review posterior | Alto: código, **Gate** y otro review por caso | No: seguir con `factory-stats` |
| **PR Writer** | Reglas de formato (título, secciones), con código | Bajo | Después: es el 3 % del costo de un **Run** en #26 |

## Los casos que ya existen

Desde el Run #27, el comentario de **Findings** guarda el commit revisado. Los ocho **Runs** con **Findings** desde entonces se pueden reproducir: el commit está en `refs/pull/<pr>/head` y su merge-base con `main` da el mismo punto fijo.

| Run | Commit revisado | Punto fijo | Diff | **Findings** del primer review | Costo por review (miles) |
| --- | --- | --- | --- | --- | --- |
| #27 | `06c3bb3` | `1197cd2` | +501/−41 | 6 | 947 |
| #28 | `585b734` | `706298a` | +362/−11 | 1 | 581 |
| #29 | `e847b41` | `9a13d2a` | +919/−680 | 4 | 822 |
| #44 | `e1670ea` | `7902027` | +636/−84 | 12 | 519 |
| #45 | `ee2be6c` | `78210c5` | +1066/−191 | 14 | 1109 |
| #46 | `0329194` | `51be5ae` | +930/−146 | 12 | 859 |
| #49 | `4b87a6f` | `78210c5` | +948/−123 | 9 | 558 |
| #51 | `28e5708` | `51be5ae` | +525/−29 | 6 | 375 |

El costo usa las unidades de #26: tokens equivalentes a entrada nueva de Opus (escritura de cache 1,25×, lectura 0,1×, salida 5×). En #29 es el promedio de sus dos reviews.

Los Runs #5 y #50 terminaron sin **Findings** y sirven de control: cada **Finding** nuevo ahí es ruido o algo que se escapó.

### Lo que esos casos no dicen

- **Un Finding publicado no es una verdad.** El **Implementer** corrige todos, así que nadie marcó cuáles sobraban.
- **No hay lista de lo que se escapó.** Los commits propios posteriores no la dan: el de #44 arregla un test intermitente que falló en CI, los de #16 y #29 aplican correcciones de **Findings** ya publicados y el de #49 es un merge de `main`.

Por eso hace falta otra clase de caso: **defectos sembrados**. Se toma un commit bueno y se le saca un test, se rompe un comportamiento del spec o se deja un enlace viejo. Ahí la respuesta correcta se conoce, y puntuar es comparar eje y archivo con código, sin modelo.

## Cómo puntuar

La guía de Anthropic pide casos parecidos al trabajo real, puntuar de forma automática siempre que se pueda y preferir muchos casos con una señal algo peor a pocos corregidos a mano.

1. **Defectos sembrados encontrados**: con código. Es la métrica principal.
2. **Findings conocidos que reaparecen**: eje y archivo con código; si el texto difiere, un modelo decide si es el mismo problema.
3. **Findings nuevos**: se cuentan y se mira una muestra a mano. Muchos en los controles son una señal de ruido.
4. **Tokens y duración**: ya los informa el adapter.

## Cuánto cuesta

Un **Run** de #26 costó en promedio 1817 mil, en las mismas unidades.

| Alcance | Reviews | Costo (miles) | En **Runs** |
| --- | --- | --- | --- |
| Medir el ruido: #28, #44, #49 y #51, una vez más cada uno | 4 | ≈2000 | ≈1 |
| Comparar dos configs con esos 4 casos, 2 veces cada una | 16 | ≈8100 | ≈4,5 |
| Comparar dos configs con los 8 casos, 3 veces cada una | 48 | ≈34 600 | ≈19 |

La última fila cuesta más que los trece **Runs** que mide hoy `factory-stats`, si cuestan lo mismo que los de #26. Un eval no puede correr en cada PR ni en CI: se lanza a mano, cuando cambia un prompt, un modelo o un effort.

## Cómo encajaría

```text
make factory-eval ROLE=reviewer
  por cada caso:
    clon aislado en el commit revisado
    Brief armado con el prompt y la config que se prueban
    el mismo adapter y los mismos permisos que un Run
    guardar Report, tokens y duración
  puntuar contra los Findings esperados
  comparar con la corrida de referencia
```

- **El motor en `factory/`, los casos en la raíz.** El motor sirve a cualquier cliente. Los casos nombran issues y commits de este repo, que no pueden viajar.
- **Un clon y no un worktree.** Un worktree comparte los commits posteriores, y el **Reviewer** puede leer git: vería la corrección que tiene que encontrar.
- **El Brief se arma, no se copia.** Hay **Briefs** guardados en `.factory/`, pero traen el prompt de ese momento. Armarlo hoy vive en funciones privadas del paquete `driver`: hay que exponer un punto de entrada.
- **`claude plugin eval` no alcanza.** Evalúa plugins, y los **Roles** no lo son: habría que reproducir aparte los flags, los permisos y el schema del adapter.

## Conclusión

Sí conviene, solo para el **Reviewer** y antes de seguir bajando tokens: sin eso no se puede saber si un review más barato es un review peor.

1. **Medir el ruido** (≈1 **Run**): repetir cuatro reviews con la config actual. Si el **Reviewer** no vuelve a encontrar buena parte de sus propios **Findings**, comparar configs con pocos casos no prueba nada, y hay que apoyarse en los defectos sembrados.
2. **Sembrar entre 8 y 12 defectos** repartidos en esos cuatro casos, la mitad por eje.
3. **Usarlo en #33** (effort `medium`) y después en #34. Fijar antes de correrlo qué pérdida se acepta.

Las preguntas que quedaban abiertas (qué pérdida se acepta, dónde vive el motor y si «Eval» entra al glosario) se contestaron en #72.
