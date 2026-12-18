# Stage de PR

Después del review, el **Driver**:

1. Invoca al **PR Writer** ([`roles/pr_writer/`](../../roles/pr_writer)) en el worktree del **Run**, con el issue, el punto fijo (para que lea el diff con `git diff`) y los trailers `Behavior-Change:` del **Run Ledger** ([Resume](resume.md#resume)), que el **Driver** lee de git: los de un commit sin `Factory-Run: <n>`, como uno humano en la rama del PR, no llegan. Su **Report** trae `title`, que el schema valida contra el formato Conventional Commits, y `summary`, `evidence` y `merge_danger` en markdown. Un **Attempt** del **PR Writer** falla por `side_effect` si cambia `HEAD` o la rama o si deja el worktree sucio, igual que el **Reviewer**. Sus **Attempts** son los de `attempts.pr`.
2. Corre el **Gate** del ticket una última vez (logs en `.factory/issue-<n>/pr/gate/`).
3. Pone el título y arma el cuerpo del PR con los títulos `## Summary`, `## Evidence` y `## Merge Danger`, cada uno una sola vez: si un texto del **PR Writer** empieza con su propio título, el **Driver** lo saca y conserva el resto, incluidos sus subtítulos. Al final de la Evidence, el **Driver** agrega el resultado del **Gate** final: con el **Gate** en verde, dice que `make factory-gate` quedó en verde; en rojo, dice que está en rojo y que falló `make factory-gate`, sin afirmar que esté en verde. El **PR Writer** no dice nada del **Gate**: su Evidence cuenta qué prueba el diff. Cierran el cuerpo las líneas `Closes` (`Closes #<n>` en un **Direct Run**; una por ticket y otra para el issue en un **Run** con **Breakdown**), que regenera el **Driver**.
4. Con el **Gate** final en rojo, el **Run** frena con el PR en draft. En verde, marca el PR listo para review, sin esperar a CI.
5. Borra el worktree.
