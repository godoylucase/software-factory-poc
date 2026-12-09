## Qué es este proyecto

TODO(factory): en dos o tres oraciones, qué hace el proyecto y para quién. Es lo primero que lee cada **Role** de la software factory.

## Convenciones

TODO(factory): las convenciones que un agente tiene que respetar y no deduce del código: idioma de identificadores y documentación, estructura de directorios, vocabulario del dominio (ver `GLOSSARY.md`).

## Estándares de código

La guía de estilo y cuándo preguntar están en `CODING_STANDARDS.md`. Quien implementa lo lee antes de escribir código; quien revisa lo usa como referencia de Standards.

## Comandos de calidad

TODO(factory): qué comandos corre quien escribe código antes de dar un cambio por terminado (formato, lint, tests). La factory corre además `make factory-gate`, el Gate de cada ticket.

## Software factory

`factory/` es la software factory, copiada de su repo de origen: no se edita acá. Para llevar un issue `ready-for-agent` a un PR, el HumanEngineer corre `make factory ISSUE=<n>`, nunca un agente.

- **Breakdown**: `/to-tickets` sigue la [regla de `/to-tickets` de la factory](factory/docs/to-tickets.md), que manda sobre el paso de publicación del skill.
