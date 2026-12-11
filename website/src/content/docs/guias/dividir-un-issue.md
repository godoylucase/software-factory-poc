---
title: Dividir un issue grande
description: Cómo partir un cambio en tickets que la factory resuelve en paralelo.
---

Un issue muy grande le da demasiado trabajo a un solo agente, y el pull request que sale cuesta revisarlo. La solución es dividirlo en tickets más chicos antes de correr la factory. A esa lista se la llama `Breakdown`.

## Pasos

1. En Claude Code, parado en tu repo, pedí la división:

   ```text
   /to-tickets 42
   ```

2. Revisá los tickets que propone y qué depende de qué. Nada corre hasta que los aprobás.

3. En la misma carpeta, corré la factory:

   ```bash
   make factory ISSUE=42
   ```

La división queda guardada en tu carpeta local, así que los dos comandos tienen que correr en la misma. Si no, la factory trata al issue como uno solo.

## Qué hace la factory con los tickets

1. Los publica en GitHub como sub-issues del issue original.
2. Resuelve hasta tres a la vez, respetando las dependencias. El límite se cambia en la [configuración](/referencia/configuracion/).
3. Los junta de a uno en una misma rama, corriendo tus pruebas después de cada uno.
4. Revisa el conjunto y abre un solo pull request.
