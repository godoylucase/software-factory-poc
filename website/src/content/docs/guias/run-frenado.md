---
title: Qué hacer si un Run frena
description: Cómo destrabar un Run y retomarlo según la causa.
---

La factory prefiere frenar antes que entregarte algo en lo que no se puede confiar. Cuando pasa, la terminal dice la causa. La destrabás y volvés a correr el mismo comando:

```bash
make factory ISSUE=42
```

Eso se llama `Resume`: la factory mira qué quedó hecho en GitHub y sigue desde ahí.

:::caution
Al retomar, la copia de trabajo de la factory se crea de nuevo desde GitHub. Si arreglaste algo a mano ahí adentro, pushealo antes o se pierde.
:::

## El agente te hizo una pregunta

Pasa cuando falta una decisión que no está en el issue ni en tu repo y que tu [`AUTONOMY.md`](/personalizar/arquitectura-y-estandares/#cuándo-preguntar) no le deja tomar solo. Las preguntas llegan juntas, y cada una trae qué recomienda el `Implementer` y por qué pregunta: por duda, porque tu política lo pide o porque el issue se contradice. Si una pregunta te sobraba, ajustá tu política.

1. Contestá con un comentario en el issue donde está la pregunta. Un «sí» acepta la recomendación.
2. Cambiá la etiqueta `needs-info` por `ready-for-agent`.
3. Corré el comando otra vez.

## La configuración del repo está incompleta

La factory lo detecta antes de empezar. Corré `make factory-doctor`, arreglá lo que liste, llevá el arreglo a tu rama principal y retomá. Si actualizaste la factory y falta `AUTONOMY.md`, `make factory-init` lo crea.

Un `Run` que quedó abierto desde antes de actualizar frena igual al retomarlo, porque su rama no tiene el archivo: llevá tu rama principal a la rama del `Run` y retomá.

## Las pruebas siguen en rojo

El agente agotó sus intentos sin dejar el `Gate` en verde. Mirá el log en `.factory/issue-<n>/attempts/`. Muchas veces la causa es un issue ambiguo o una prueba que ya era inestable, y conviene corregir eso antes de retomar.

## El modelo o la herramienta fallaron

Si el mensaje habla de `runtime` y frenó sin reintentar, revisá en [`factory.json`](/referencia/configuracion/) el ejecutable, el modelo y el esfuerzo. Un corte pasajero de la API no necesita cambios: la factory reintenta sola y, si igual frena, alcanza con retomar.

## Un ticket está bloqueado

En un issue dividido en partes, un ticket no corre si le falta `ready-for-agent` o si depende de un issue abierto. Ponele la etiqueta o cerrá el issue que lo bloquea.

## Se cortó la terminal o se apagó la máquina

Corré el comando otra vez, desde la misma carpeta que muestra el [Dashboard](/guias/seguir-un-run/).
