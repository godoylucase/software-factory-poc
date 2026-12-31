---
title: Comandos
description: Todos los comandos de la factory.
---

Se corren desde la raíz de tu repo, salvo `deploy`.

| Comando | Qué hace |
| --- | --- |
| `make factory ISSUE=<n>` | Lleva el issue `<n>` a un pull request. Si ya había empezado, lo retoma. |
| `make factory-init` | Crea los archivos que le faltan a tu repo. No modifica los existentes. |
| `make factory-doctor` | Revisa la instalación y lista cada problema con su arreglo. |
| `make factory-dashboard` | Abre una página local para seguir los `Run`s. |
| `make factory-stats` | Muestra cuántos `Run`s llegaron al merge sin tu ayuda, cuántos tokens costó cada pull request y cuántas decisiones tomó solo el `Implementer` en cada `Run` («desconocida» en uno de una versión anterior). |
| `make -C factory deploy TO=<ruta>` | Desde el repo de origen, instala o actualiza la factory en otro repo. |

## `factory-stats`

Para mirar solo los `Run`s que empezaron desde una fecha, en UTC:

```bash
make factory-stats SINCE=2026-12-01
```

## `factory-init` en un repo nuevo

Antes de que tu `Makefile` incluya la factory, hay que nombrar el archivo:

```bash
make -f factory/factory.mk factory-init
```
