# La factory vive en su propio repo y se construye a sí misma

Concreta la «mudanza futura» que dejó abierta el [ADR 0002](0002-factory-boundary.md).

Con la frontera del ADR 0002, todo lo de la factory vivía bajo `factory/` y funcionaba sola, pero seguía en el repo de su primer cliente. Sus issues se mezclaban con los del proyecto cliente, su CI corría junto al de ese proyecto y su versión dependía de un repo que no era el suyo. Faltaba decidir dos cosas. La primera, cómo se desarrolla la factory en su propio repo sin mantener dos estructuras, una para desarrollarla y otra para distribuirla. La segunda, qué hacer con lo que es de la factory pero no tiene que llegar a los clientes.

## Decisión

1. **La factory se muda a su propio repo** con el historial de `factory/`. El módulo Go pasa a `github.com/godoylucase/software-factory-poc/factory`. Los issues abiertos de la factory se transfieren al repo nuevo, y el repo de origen queda como un cliente más.
2. **El repo es su propio primer cliente, con la misma estructura que cualquier otro.** La factory sigue en `factory/`, y la raíz cumple el contrato del cliente ([ADR 0003](0003-client-contract.md)) con `include factory/factory.mk`, `factory-gate`, `factory.json`, `AGENTS.md` y `CLAUDE.md`. Así `make factory ISSUE=<n>` corre sobre los issues de la propia factory, y `make -C factory deploy` instala en los clientes exactamente lo mismo que se desarrolla y se prueba acá.
3. **Lo que se distribuye es `factory/`, y la raíz es interna.** `deploy` ya copia solo `factory/`, así que lo que vive en la raíz (el `AGENTS.md` de este repo como cliente, `docs/agents/`, el CI, las skills y el sitio de `website/`) está versionado y no llega a ningún cliente. No hace falta una lista de exclusión.
4. **El glosario y los ADRs se quedan en `factory/`.** Son parte del producto, viajan a los clientes y no se copian a la raíz. Los **context pointers** de `factory.json` apuntan a `factory/CODING_STANDARDS.md` y `factory/GLOSSARY.md`.

## Por qué

- **Una sola estructura que mantener.** Si el repo de la factory tuviera otro layout que el de un cliente, cada cambio en `factory.mk`, `deploy` o el contrato habría que pensarlo dos veces. Siendo un cliente más, cada **Run** sobre la propia factory prueba el contrato del cliente.
- **La frontera ya estaba trazada.** El ADR 0002 dejó todo lo de la factory bajo `factory/`, con la prueba de que funciona sola copiada fuera del repo. La mudanza es mover ese directorio con su historial.
- **Lo interno queda fuera de `factory/` por su ubicación.** Una lista de exclusión dentro de `factory/` sería un mecanismo más que mantener y probar, para un caso que hoy no existe.

## Opciones consideradas

| Opción | Por qué se descartó |
| --- | --- |
| La factory en la raíz del repo nuevo, sin `factory/` | El repo dejaría de tener la estructura de un cliente: `factory.mk`, `deploy` y el contrato se probarían con un layout que ningún cliente tiene, y `make factory` no podría correr sobre los propios issues sin otro mecanismo. |
| Un `.factory-ignore` desde el principio | Ningún archivo lo necesita hoy, porque lo interno vive en la raíz. Se suma cuando aparezca algo que tenga que estar dentro de `factory/` sin distribuirse. |
| Glosario y ADRs en la raíz, como en un repo de un solo contexto | Dejarían de llegar a los clientes, que los necesitan para entender el vocabulario de los mensajes del **Driver** y las decisiones detrás del contrato. |

## Consecuencias

- **Cambia el import path** de todos los paquetes. Un cliente no importa la factory, así que no lo nota: la recibe copiada con `deploy`.
- **El primer cliente deja de desarrollar la factory.** Su `factory/` pasa a ser una copia que se actualiza con `deploy` desde acá, y lo que tenía para desarrollarla (la prueba de separación, el CI y Dependabot de `factory/`) se va o se mueve a este repo.
- **El Driver que construye un cambio es el del checkout que lo lanza.** `make factory` corre `factory/` desde el código fuente del checkout, así que un **Run** que cambia la factory lo construye el **Driver** de la versión anterior, y el cambio se ve recién en el próximo **Run** después del merge.
- **Los enlaces a issues y PRs anteriores** en los ADRs 0001 a 0004 y en el historial siguen apuntando al repo del primer cliente, donde se tomaron esas decisiones.
