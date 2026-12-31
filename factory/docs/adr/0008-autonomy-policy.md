# La Autonomy Policy: qué decide solo un Atomic Agent, el registro de lo que decidió y una sola ronda de review

Actualiza la tabla del punto 2 del [ADR 0003](0003-client-contract.md) y el punto 13 del [ADR 0001](0001-deterministic-driver-and-atomic-agents.md), que siguen vigentes en todo lo demás.

El **Implementer** resolvía solo cosas que el spec no fijaba y el HumanEngineer no se enteraba: para encontrarlas había que leer el diff entero o comparar a mano el commit con los **Findings**. Otras veces frenaba el **Run** para preguntar algo que ya tenía una respuesta clara, y el HumanEngineer contestaba «sí» a la recomendación. Ningún archivo decía qué podía decidir solo y qué tenía que preguntar: el prompt fijaba algunos casos y el template de `CODING_STANDARDS.md` tenía una sección «Cuándo preguntar» que cada cliente llenaba a su manera. Además, el **Reviewer** marcaba como **Finding** todo lo que el spec no fijaba y el código había decidido por su cuenta, aunque la decisión fuera razonable, y el comentario de **Findings** decía «corregidos todos» sin contar qué pasó con cada uno.

Decidimos que cada cliente ponga el límite en un archivo propio, que lo que se decide sin preguntar quede registrado donde el HumanEngineer lo vea, y que las dos cosas salgan juntas: la política sin el registro haría que se decida más sin que nadie se entere.

## Decisión

1. **La Autonomy Policy es `AUTONOMY.md`, siempre en la raíz del cliente**, sin campo de config para moverla. Dice qué decide solo un **Atomic Agent** durante un **Run** y qué le pregunta al HumanEngineer. Es un requisito propio del contrato, aparte de `context_pointers`: esa lista está escrita en el `factory.json` de cada cliente, así que cambiar su valor por defecto no les llegaría a los actuales. `factory-init` la crea desde un template listo para usar, sin marcas `TODO(factory):`, y `factory-doctor` y el preflight frenan si falta, con el arreglo. Ninguno revisa su contenido.
2. **«Cuándo preguntar» sale del template de `CODING_STANDARDS.md`**, y el template de `AGENTS.md` manda a `AUTONOMY.md` para eso. A un cliente actual se le sugiere mover esa sección, sin chequeo ni aviso: mientras tanto sigue valiendo como un context pointer más.
3. **Qué regla gana.** Dos reglas son fijas y ningún cliente las afloja: los efectos laterales prohibidos y elegir entre dos comportamientos que se contradicen, que es siempre un `open_question`. El seam de test nuevo y apartarse de un detalle técnico del spec pasan del prompt del **Implementer** a la política. Si otro context pointer también dice cuándo preguntar, gana la regla más estricta.
4. **Quién la recibe.** El **Brief** del **Implementer**, en todos sus **Attempts** (implementación, integración y corrección), y el del **Reviewer** la nombran como ruta en una sección propia, igual que los context pointers. El **PR Writer** no la recibe. En el eje Spec del review, es un **Finding** una decisión que había que preguntar según la política, o una que no se contó; una permitida y contada no lo es, aunque el **Reviewer** hubiera elegido otra cosa.
5. **Un Run no cambia su propia política.** El **Driver** compara el `AUTONOMY.md` de la raíz antes y después de cada **Attempt**; si cambió, se borró o se movió, el **Attempt** falla por `side_effect`. Un **Finding** que pide editarla, o editar una carpeta protegida del runtime, no frena el **Run**: el **Implementer** corrige el resto y registra una **Autonomous Decision** que dice qué quedó pendiente.
6. **Cada Autonomous Decision queda en el Run Ledger.** El **Report** del **Implementer** trae una lista obligatoria, vacía si no hubo, con cuatro datos por decisión: qué había que decidir, qué se eligió, qué se descartó y por qué. El **Driver** la guarda en trailers de su commit, solo la del **Report** aceptado y una sola vez, y un commit con trabajo del **Implementer** lleva el registro aunque esté vacío, para distinguir «no hubo decisiones» de un commit de un **Driver** anterior. De ahí la copian el **Brief** del **Reviewer** y el de la corrección, el PR y el **Run Summary**, y `factory-stats` cuenta cuántas hubo por **Run**.
7. **El PR tiene la sección «Decisiones tomadas sin preguntar»**, justo después del Summary. La escribe el **Driver**, textual, separa las tomadas al corregir el review, que no vio ningún **Reviewer**, y dice «Ninguna» si no hubo.
8. **Cada pregunta trae qué recomienda y por qué pregunta** (duda, «Preguntar siempre» o contradicción), y cada **Finding** corregido dice qué se hizo con él al lado de su **Finding** en el comentario del PR.
9. **Hay una sola ronda de review.** Después de corregir no se vuelve a revisar, mientras el HumanEngineer mire el PR antes del merge. Lo que el **Implementer** decidió al corregir lo ve el HumanEngineer en su propia subsección del PR.

## Por qué

- **El límite lo pone cada cliente.** Qué es fácil de cambiar después y qué es contrato depende del repo. Un prompt único pregunta de más en uno y de menos en otro.
- **Que el error más probable sea el más barato.** Una decisión permitida y contada se revisa en el PR y se cambia con otro PR. Una pregunta innecesaria cuesta un **Resume**, y una decisión que había que preguntar y nadie vio cuesta un merge equivocado. Por eso, ante la duda, se pregunta.
- **Contestar con un «sí».** Con la recomendación y el motivo, el HumanEngineer acepta o corrige sin reconstruir el contexto, y sabe qué ajustar en la política si la pregunta sobraba.
- **Lo escribe el Driver, no un modelo.** Copiar las decisiones del **Run Ledger** al PR no resume ni saltea ninguna, y como viven en git, un **Resume** las conserva sin estado propio, como pide el [ADR 0001](0001-deterministic-driver-and-atomic-agents.md).
- **Un Atomic Agent no se da más permisos.** Si un **Attempt** pudiera editar la política, la regla dependería de que el modelo no lo haga.
- **Una segunda ronda no paga lo que cuesta.** Otro review completo cuesta cerca de un cuarto del **Run**, se pagaría en casi todos (36 de 39), no garantiza terminar y no está claro que hubiera evitado los errores conocidos. Mostrar aparte lo decidido al corregir le da al HumanEngineer lo mismo a costo cero.

## Opciones consideradas

| Opción | Por qué se descartó |
| --- | --- |
| Dejar «Cuándo preguntar» en `CODING_STANDARDS.md` | Mezcla la guía de estilo con un límite de autonomía, y como el archivo es un context pointer más, no se puede exigir ni nombrar desde el prompt. |
| Sumar `AUTONOMY.md` al valor por defecto de `context_pointers` | No les llega a los clientes actuales, que tienen la lista escrita en su `factory.json`. |
| Avisar con una versión de la factory en lugar de frenar si falta | Un **Run** sin política decide sin límite escrito, justo lo que el cambio quiere evitar. Frenar en el preflight cuesta un comando y un commit. |
| Que el PR Writer escriba la sección de decisiones | Un modelo puede resumirlas o saltear alguna. El **Driver** las copia textuales. |
| Un segundo review completo después de corregir | Ver la última razón de «Por qué». |
| Un review solo de la corrección | Tiene los mismos costos de una invocación más por **Run** y tampoco garantiza terminar. |
| Un modelo aparte que resuelva las dudas del **Implementer** | Suma invocaciones a cada **Run** y mueve la decisión a otro modelo sin sacarla de un modelo: el HumanEngineer sigue sin enterarse. La recomendación en cada pregunta y el registro resuelven lo mismo sin costo extra. |

## Consecuencias

- **Actualiza la tabla del punto 2 del [ADR 0003](0003-client-contract.md):** el cliente aporta además `AUTONOMY.md`, y la factory, su template. El resto del ADR 0003 no cambia, y el requisito nuevo suma su caso al test de punta a punta del punto 8.
- **Actualiza el punto 13 del [ADR 0001](0001-deterministic-driver-and-atomic-agents.md):** lo que el spec no fija lo sigue decidiendo el **Implementer**, pero qué decide solo y qué pregunta lo dice `AUTONOMY.md`, no `CODING_STANDARDS.md`.
- **La versión de la factory sube la menor**, porque es un requisito nuevo del contrato.
- **Un Run abierto antes de este cambio frena en su Resume** hasta llevar la rama base, con `AUTONOMY.md`, a la rama del **Run**. Sus commits anteriores no registran decisiones, y el PR lo dice en lugar de «Ninguna».
- **Un Run Summary anterior se sigue leyendo**: sus decisiones figuran como desconocidas, no como cero.
- **Un freno por `open_question` no registra decisiones:** se pierden junto con las ediciones del **Attempt**, como antes.
- **Ningún test dice si los Atomic Agents siguen bien la política.** Eso lo mira la **Retro** de los primeros **Runs**.
- **No cubre qué PR se mergea sin preguntar**: la **Autonomy Policy** termina donde termina el **Run**.
