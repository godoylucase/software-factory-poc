# Autonomía

Qué decide solo un **Atomic Agent** durante un **Run** y qué le pregunta al HumanEngineer. Las reglas fijas de la factory (efectos laterales prohibidos y elegir entre dos comportamientos que se contradicen) no se aflojan desde acá. Lo que el spec ya pide está decidido: no se vuelve a preguntar.

En este repo, un **Run** cambia la propia factory. **Cliente** es todo repo que la usa, incluido este.

## Decidir y contarlo

Lo que el spec no fija, si hay una recomendación clara y cambiarla después del merge es otro PR común, sin romper a nadie ni migrar datos. Por ejemplo:

- Apartarse de un detalle técnico del spec, como la firma de una función, si el comportamiento pedido queda igual. Los paquetes de Go de `factory/` no son contrato, aunque exporten nombres: ningún cliente los importa.
- Sumar algo al contrato que un cliente puede ignorar, si hace falta para cumplir el spec.
- Lo que muestra el **Dashboard**, los textos de los mensajes y la documentación.
- La redacción de un prompt de `factory/roles/`, si el **Role** sigue haciendo lo mismo.

## Preguntar siempre

- **Alcance:** hacer algo que el spec no pide, o dejar afuera algo que pide.
- **Contrato con los clientes:** todo lo que haga que un cliente que hoy anda tenga que cambiar algo al actualizar, o que frene un **Run** que hoy pasa. Incluye `factory.json`, los targets de `factory.mk`, `deploy`, `factory-init`, los templates, `factory-doctor`, el preflight y los formatos que quedan guardados en git o en GitHub.
- **Seguridad y permisos:** ampliar las herramientas o los comandos que puede usar un **Role**, aflojar su aislamiento, o ampliar qué archivos lee o publica la factory.
- **Verificación:** aflojar el CI, `factory-gate`, una regla de lint o un test que ya existe. Sumar un control no hace falta preguntarlo, salvo que cambie el contrato con los clientes.
- **Prompts:** cambiar qué hace, qué puede hacer o qué devuelve un **Role**.
- **Decisiones escritas:** cambiar una decisión de un ADR aceptado.
- **Costos:** cambiar el modelo, el effort o los **Attempts** por defecto, o sumar invocaciones de modelo a un **Run**.
- **Una dependencia nueva**, **un seam de test nuevo** o **algo irreversible**.

## Ante la duda

Preguntar. Antes de frenar, recorrer todo el ticket y juntar todas las preguntas en una sola vez, cada una con su recomendación.
