# Work Log

Top-level trace of completed work and key decisions. One entry per task moved to Done — newest at top. Keep entries short (3–5 lines); detailed steps stay in each task's `### Plan` in `DONE.md`.

**Entry template** (insert after this header, before existing entries):

```markdown
## TASK-### — YYYY-MM-DD
**What:** One-line summary of what was delivered.
**Decisions:** Key choices made and why (skip if none).
**Outcome:** Result or follow-ups (skip if obvious from What).

---
```

## TASK-001 — 2026-12-06
**What:** Fin de partie : restes de Wine (umu.exe, services) arrêtés 30 s après la sortie du jeu (`EXIT_GRACE`), `--stop` et « Quitter : <jeu> » dans le tray.
**Decisions:** Pas de règle CPU ni de délai sur le jeu lui-même : on n'agit qu'une fois tous les .exe hors `C:\windows` terminés ; `--stop` plutôt que `--umount` pour garder la fin normale (synchro des sauvegardes).
**Outcome:** Validé sur Tempest Rising : tray (arrêt et démontage en 2 s) et arrêt automatique réel (umu.exe bloqué par sa fenêtre de rapport de bug, arrêté 30 s après la fin du jeu). Suite possible : option B (jeu figé sans fenêtre).

---
