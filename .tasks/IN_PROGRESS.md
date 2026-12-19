# In Progress

## TASK-038: Agent 20 : raccourcis Steam des jeux installés (/v1/steam)
**Priority:** P2
**Updated:** 2026-12-19 11:24

Ajouter, mettre à jour et retirer le raccourci Steam d'un jeu installé, avec ses images, sans toucher aux autres raccourcis. Steam ouvert : demande gardée et appliquée à sa fermeture ; redémarrage sur demande.

### Plan

- `internal/steam` (shortcuts.vdf, compte, images, processus) et `internal/agent/steam.go` : routes `/v1/steam*`, agent 20, contrat et `docs/agent.md`.
- Jamais d'écriture Steam ouvert : demande gardée et faite à sa fermeture. Fichier non réécrit à l'octet près : laissé intact.
- Copie de sauvegarde gardée 10 min : celle d'avant une série d'ajouts.
- Essai avec un faux Steam : fermeture, ajout, relance avec ses arguments d'origine. Reste : essai sur un vrai client.

---
