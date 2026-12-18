# Limitar cuánto crece el contexto de un Attempt

No agregamos reglas a la factory (en los prompts, los permisos o el **Breakdown**) con el objetivo de que el contexto de un **Attempt** largo crezca menos.

## Por qué queda afuera

El pedido salió del Run #16, donde el **Implementer** pasó de 46k a 352k tokens de contexto en un solo **Attempt**. Los **Runs** siguientes no lo repitieron. Primera implementación de cada uno, según `events.jsonl`:

| Run | Contexto inicial | Contexto final | Llamadas al modelo | Suma del contexto de todas las llamadas |
|---|---|---|---|---|
| #5 | 41k | 85k | 16 | 1,12M |
| #16 | 46k | 352k | 11 | 2,81M |
| #27 | 47k | 151k | 24 | 2,63M |
| #28 | 40k | 136k | 34 | 3,47M |

El #16 fue también el cambio más grande (+834/−63 en 26 archivos) y leyó unos 528k caracteres en 43 Reads, 37 sin límite de líneas. El #27 y el #28 leyeron entre 130k y 140k.

El pico tampoco explica todo el costo: el #28 terminó con menos de la mitad del contexto del #16 y sumó más tokens, porque hizo el triple de llamadas. Y ninguna de las palancas propuestas tiene una medición que la respalde:

- **Leer por partes**: baja lo que entra en cada Read, pero puede sumar llamadas, y cada llamada vuelve a leer el contexto acumulado.
- **Explorar en un subagente**: paga otro contexto base.
- **Partir en tickets más chicos**: paga un **Implementer** más, con su contexto base, por cada ticket.

## Qué la reabriría

Que el contexto de otro **Attempt** pase de 250k tokens después de mergear #29, que parte el README de la factory. Con un segundo caso se puede ver qué tienen en común y elegir una palanca.

## Pedidos anteriores

- #31: «El contexto de un Attempt largo crece hasta cientos de miles de tokens»
