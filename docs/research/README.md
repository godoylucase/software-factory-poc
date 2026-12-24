# Research

Acá van las investigaciones abiertas: herramientas, enfoques o datos que se estudian antes de decidir algo sobre la factory. Vive en la raíz y no en `factory/` porque es trabajo interno de este repo y no viaja a los clientes.

## Qué lleva cada documento

Un archivo por pregunta, con nombre en kebab-case. Cada uno incluye:

- **La pregunta** que responde, en una o dos oraciones.
- **Fuentes y fecha**: de dónde sale cada dato y cuándo se consultó. Las herramientas cambian rápido y un research sin fecha no se puede volver a evaluar.
- **Qué se verificó y qué no**: lo que salió de una fuente primaria (código, documentación oficial, una prueba) separado de lo que sale de guías de terceros, de la memoria o de una inferencia.
- **Conclusión**: qué significa para la factory y qué preguntas quedan abiertas.

## Cuándo un research deja de ser research

Si termina en una decisión, la decisión va a su lugar y el research queda como respaldo, enlazado desde ahí:

- Algo que la factory adopta: un ADR en `factory/docs/adr/`.
- Algo que la factory descarta: un registro en `.out-of-scope/`.
- Algo que hay que construir: un issue.

## Índice

- [Herramientas de agentes de código y la software factory](herramientas-de-agentes-de-codigo.md): pi, herdr, Orca y otras, ordenadas por capa, y su relación con el **Driver**.
- [Evals de los Roles](evals-de-los-roles.md): qué **Role** conviene evaluar primero, con qué casos y a qué costo.
