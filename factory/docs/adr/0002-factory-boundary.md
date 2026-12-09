# Frontera de la factory: `factory/` funciona sola y el resto del repo es un cliente

Reemplaza la consecuencia del [ADR 0001](0001-deterministic-driver-and-atomic-agents.md) que ponía las reglas de los **Roles** en una sección de `AGENTS.md`.

La factory y el motor conviven en el mismo repo. El código de `factory/` ya era un módulo Go aparte que no importa nada del motor, pero su documentación, su config de lint, sus comandos de calidad y parte de las reglas de sus **Roles** vivían en la raíz, y sus prompts nombraban cosas propias del motor. No se podía decir qué era de la factory y qué era de este proyecto como cliente suyo. Decidimos trazar la frontera dentro del mismo repo ([#115](https://github.com/godoylucase/event-handlers/issues/115)): **`factory/` contiene todo lo que es de la factory y funciona sola; el resto del repo es un cliente que la usa.**

## Decisión

1. **Todo lo de la factory vive bajo `factory/`:** el código, los prompts de los **Roles**, el schema de tickets, su `Makefile`, su `.golangci.yml`, su `.gitignore`, su `GLOSSARY.md` y sus ADRs en `docs/adr/`, su `AGENTS.md`, `CLAUDE.md` y `CODING_STANDARDS.md`, y un `README.md` con el contrato del cliente.
2. **Del lado del cliente quedan** la config del **Driver** para este proyecto (`factory.json`), el target `factory` del `Makefile`, el `AGENTS.md` de la raíz con la regla de `/to-tickets` y el manual operativo en `docs/agents/software-factory.md`.
3. **El criterio es ejecutable:** `factory/` copiada a un directorio vacío pasa su propio `make check`. Un test de la factory que lea un archivo de la raíz rompe ese criterio.
4. **Lo que la raíz puede seguir sabiendo de `factory/`** es una lista cerrada:
   - el target `factory` del `Makefile`;
   - la delegación del `Makefile` de la raíz en `$(MAKE) -C factory <target>`;
   - la exclusión de `factory/` en release-please y en `glossary-check`;
   - la entrada `/factory` de Dependabot;
   - la prueba de separación: `scripts/check-factory-standalone.sh`, el target `test-factory-standalone` y su job de CI, que copian `factory/` fuera del repo y corren su `make check`;
   - el puntero del `AGENTS.md` de la raíz a `factory/AGENTS.md`;
   - los enlaces de la documentación.

   Cualquier otra dependencia de la raíz sobre el interior de `factory/`, o de `factory/` sobre la raíz, rompe la frontera.

   **Actualizada por el [ADR 0003](0003-client-contract.md):** el `include factory/factory.mk` reemplaza al target `factory` y la lista suma lo que el contrato del cliente le pide a la raíz.
5. **Las reglas de los Roles viajan en sus prompts.** Las reglas de la sección «Reglas para los Roles» valen para cualquier proyecto, así que pasan del `AGENTS.md` de la raíz a los prompts de `factory/roles/` a los que les corresponden, y esa sección desaparece. Los prompts dejan de nombrar lo propio de este proyecto.

## Por qué

- **Saber de quién es cada archivo.** Con la frontera, quien cambia la factory sabe qué puede tocar sin mirar el motor, y quien cambia el motor no rompe la factory.
- **Verificar la factory sola.** Si `factory/` pasa su `make check` fuera del repo, se puede cambiar sin correr los checks del motor, y CI detecta cuando vuelve a depender de la raíz.
- **Sumar otro cliente sin leer el código del Driver.** El contrato del cliente en `factory/README.md` dice lo que un proyecto necesita para usar la factory.
- **Dejar lista una mudanza futura.** Con todo bajo `factory/`, llevarla a otro repo es mover un directorio con su historial; esa mudanza tendrá su propio spec.

## Opciones consideradas

| Opción | Por qué se descartó |
| --- | --- |
| Mudar la factory a otro repo ahora | Suma versionado, CI y transferencia de issues sin que haga falta para separar responsabilidades. Queda para un spec propio. |
| Submódulos de Git | Agregan un paso más a cada clone y a cada cambio, sin dar nada que la frontera dentro del repo no dé. |
| Dejar las reglas de los **Roles** en el `AGENTS.md` del cliente | Cada cliente tendría que copiarlas, y la factory dependería de un archivo que no controla. |

## Consecuencias

- **Reemplaza una consecuencia del ADR «Factory v2»** ([0001](0001-deterministic-driver-and-atomic-agents.md)): la que ponía las reglas para agentes en una sección corta de `AGENTS.md` para los **Roles**, que cada prompt de `factory/roles/` nombraba como context pointer. Desde este ADR esas reglas viven en los prompts de los **Roles**, y `AGENTS.md` de la raíz ya no tiene esa sección.
- **Costo aceptado: duplicación.** `.golangci.yml`, parte del `Makefile` y la guía de estilo quedan duplicados entre la raíz y `factory/`. Es lo que permite que la factory funcione sola.
- **`make check` de la raíz sigue cubriendo todo** porque delega en `factory/`, así que CI y el **Gate** no cambian.
- **No cambian** el nombre del módulo Go ni el comportamiento del **Driver**: mismos comandos, ramas, marcadores, trailers y **Run Summary**.
