# In Progress

## TASK-014: Intégration continue, distribution par les Releases GitHub, docs à jour
**Priority:** P2
**Updated:** 2026-12-18 15:30

Pas de CI ; `make lint` ignore internal/ ; binaire de 14 Mo committé 177 fois ; docs périmées (agent 11, lipgloss seule dépendance) ; worktree d'agent du 12/11 oublié.

### Plan

- Fait : ci.yml, make lint sur internal/, --update et install.sh sur les releases, docs ; CI et releases vérifiées sur GitHub (dernière : 2026.12.12-17-390fc8e).
- Fait le 18/12 (non commité) : job `scenarios` (FUSE et overlay noyau obligatoires), exigé avant toute release ; essayé dans un conteneur Ubuntu 24.04.
- SteamBox et aibox à jour ; Deck injoignable le 18/12.
- Reste : premier passage du job sur GitHub, puis retrait du binaire du dépôt (accord de l'utilisateur attendu).

---
