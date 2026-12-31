# Contrato del cliente: cada requisito tiene un chequeo y, si es un archivo, un template

Actualiza la lista cerrada del punto 4 del [ADR 0002](0002-factory-boundary.md), que sigue vigente en todo lo demás.

El [ADR 0002](0002-factory-boundary.md) dejó la factory funcionando sola dentro de `factory/`, pero sumarla a otro repo seguía siendo un trabajo manual. El contrato del cliente estaba escrito en el `README.md` y quien lo adoptaba tenía que traducirlo a archivos por su cuenta: había un solo template (`config.example.json`), varios requisitos no se comprobaban y fallaban tarde, la verificación del **Gate** se definía a medias en el `Makefile` y en `gate.targets` de la config, la rama base y los documentos que lee cada **Role** estaban fijos en el código, y la factory no tenía versión. Decidimos ([#130](https://github.com/godoylucase/event-handlers/issues/130)) que la factory traiga todo lo que necesita para integrarse, con el `Makefile` del cliente como punto central, y una regla: **todo requisito obligatorio tiene un chequeo y, si es un archivo del cliente, también un template.**

## Decisión

1. **El recorrido de un cliente nuevo** es:
   1. desde el repo de origen, `make -C factory deploy TO=<ruta absoluta del cliente>` copia `factory/`;
   2. en el cliente, `make -f factory/factory.mk factory-init` crea los archivos que faltan;
   3. el cliente completa cada `TODO(factory):` y pega las líneas que le indicó `factory-init`;
   4. `make factory-doctor` lista todo lo que falta, con su arreglo;
   5. con los archivos en la rama base, `make factory ISSUE=<n>`.

   Para actualizar, el cliente repite los pasos 1 y 4.

   Además de lo obligatorio, el contrato tiene una pieza opcional del runtime `claude`: un `.mcp.json` en la raíz con los servidores MCP de los **Atomic Agents**. No lleva template, porque puede no existir, pero sí chequeo: `factory-doctor` y el preflight lo validan si existe ([ADR 0006](0006-isolated-atomic-agents.md)).
2. **Qué aporta cada lado:**

   | Factory | Cliente |
   | --- | --- |
   | `factory.mk`, con `factory`, `factory-init` y `factory-doctor` | `Makefile`, que incluye `factory.mk` y define `factory-gate` |
   | `templates/` | `factory.json` |
   | La regla de `/to-tickets` (`docs/to-tickets.md`) | `AGENTS.md`, que enlaza esa regla, y `CLAUDE.md`, que importa `AGENTS.md` |
   | Prompts de los **Roles** y **Driver** | Los context pointers (por defecto `CODING_STANDARDS.md` y `GLOSSARY.md`) |
   | `VERSION` | `.factory/` ignorada por git y las etiquetas `ready-for-agent` y `needs-info` en GitHub |
   | El template de `AUTONOMY.md` y las reglas fijas que ningún cliente afloja | `AUTONOMY.md` en la raíz, la **Autonomy Policy** |

   **Actualizada por el [ADR 0008](0008-autonomy-policy.md):** la última fila, con la **Autonomy Policy**, es un requisito propio, aparte de los context pointers.

3. **El Gate del ticket es `make factory-gate`** y el cliente decide qué corre adentro. `gate.targets` desaparece de la config.
4. **La rama base (`github.base_branch`) y los context pointers (`context_pointers`) son configurables**, con `main` y `AGENTS.md`, `CODING_STANDARDS.md`, `GLOSSARY.md` por defecto. Siguen fijos y documentados el remoto `origin`, las dos etiquetas, la sección *Testing Decisions*, `.factory/` y el título del PR en Conventional Commits.
5. **`factory-init` nunca modifica un archivo existente:** crea los que faltan y muestra las líneas que hay que pegar en los demás.
6. **`factory-doctor` comprueba todo el contrato** (make, archivos, git, GitHub y el runtime) y lista todas las fallas juntas, cada una con su arreglo. El preflight de `make factory` corre los mismos chequeos sobre la base del **Run**.
   Un `TODO(factory):` pendiente es la marca sin un backtick justo antes: la que aparece citada como código (`` `TODO(factory):` ``), por ejemplo en la documentación de un cliente que explica el contrato, no lo está. Un archivo del cliente que factory-doctor no puede leer es una falla, no un archivo sin marca.
7. **`deploy` copia lo que git no ignora de la factory de origen, con sus cambios sin commitear**, para que quien cambia la factory la pruebe en un cliente antes de commitear; si los hay, lo avisa, porque la copia no corresponde a ningún commit aunque `VERSION` diga una versión. `TO` es la ruta absoluta de la raíz del repo cliente: `make -C factory` cambia de directorio antes de leerla, y `factory/` va al lado del `Makefile` que la incluye. Así, `deploy` se niega sin tocar el destino si `TO` es relativa, no es un repo de git o no es su raíz, si es el propio repo de origen o si `factory/` tiene cambios sin commitear en el cliente.
8. **Un test de la factory recorre el contrato de punta a punta:** crea un repo vacío, corre `deploy` y `factory-init`, comprueba que `factory-doctor` falla por los `TODO(factory):`, los completa y comprueba que da verde, con `gh` y `claude` falsos. Desde ese cliente en verde, quita cada requisito obligatorio y comprueba que `factory-doctor` lo nombra. Un requisito nuevo suma su caso ahí.
9. **La lista cerrada del punto 4 del ADR 0002 pasa a ser esta.** Lo que la raíz de un repo cliente puede saber de `factory/` es:
   - la línea `include factory/factory.mk` del `Makefile` y los targets que trae (`factory`, `factory-init`, `factory-doctor`);
   - el enlace del `AGENTS.md` del cliente a la regla de `/to-tickets` (`factory/docs/to-tickets.md`);
   - el comando `make -C factory deploy`, que se corre desde el repo de origen.

   En el repo de origen, que además desarrolla la factory, siguen valiendo los puntos del ADR 0002 que no son del cliente: la delegación del `Makefile` de la raíz en `$(MAKE) -C factory <target>`, la exclusión de `factory/` en release-please y en `glossary-check`, la entrada `/factory` de Dependabot, la prueba de separación (`scripts/check-factory-standalone.sh`, `test-factory-standalone` y su job de CI), el puntero del `AGENTS.md` de la raíz a `factory/AGENTS.md` y los enlaces de la documentación. El «target `factory` del `Makefile`» del ADR 0002 lo reemplaza el `include`.

   Cualquier otra dependencia de la raíz sobre el interior de `factory/`, o de `factory/` sobre la raíz, sigue rompiendo la frontera.

## Por qué

- **Saber qué falta antes de gastar tokens.** Un requisito sin chequeo se descubre cuando un **Atomic Agent** ya está trabajando sin las instrucciones que espera. Con `factory-doctor` y el preflight, falta algo y el **Run** no arranca.
- **Adaptar archivos en vez de deducirlos del código.** Con un template por archivo, el cliente completa las marcas `TODO(factory):` y no lee el **Driver** para saber qué escribir.
- **Instalar sin pisar nada.** `factory-init` no toca lo existente, así que la factory entra en un repo que ya tiene `Makefile` y `AGENTS.md`.
- **Usar la factory con cualquier lenguaje.** El **Gate** es un target que define el cliente; la factory solo mira su exit code.
- **Que el contrato no vuelva a quedar incompleto.** El test de punta a punta falla si un requisito deja de detectarse o si los templates dejan de alcanzar para llegar a verde.

## Opciones consideradas

| Opción | Por qué se descartó |
| --- | --- |
| Mantener `gate.targets` en la config | La verificación quedaba en dos lugares, y la config tenía que conocer targets que define el `Makefile`. |
| Que `factory-init` edite los archivos existentes | Modificaría archivos del cliente que la factory no conoce; mostrar la línea deja la decisión en el cliente. |
| Que `factory-doctor` cree las etiquetas o cambie ajustes de GitHub | Escribiría en GitHub desde un chequeo. Muestra el comando para crearlas, y los ajustes de merge quedan como sugerencia en el manual del cliente, porque el **Driver** termina antes del merge. |
| Publicar la factory como binario | Cambiaría cómo se instala, pero no los archivos del cliente. Queda para más adelante. |

## Consecuencias

- **Actualiza el punto 4 del [ADR 0002](0002-factory-boundary.md)** con la lista del punto 9. El resto del ADR 0002 no cambia.
- **Un `factory.json` con `gate.targets` frena** con un mensaje que explica cómo pasarlo a `factory-gate`.
- **Un Run abierto antes de este cambio frena en su Resume**, porque su rama no tiene `factory-gate` ni los demás archivos del contrato; hay que llevar la rama base a la rama del **Run**.
- **Costos aceptados:** el código de la factory queda versionado en cada cliente y hace falta Go para correrla, aunque el cliente use otro lenguaje; el **Run Summary** pierde el nombre del target interno de `factory-gate` que falló, que queda en el log.
