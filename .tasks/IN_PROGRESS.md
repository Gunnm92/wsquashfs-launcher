# In Progress

## TASK-014: Intégration continue, distribution par les Releases GitHub, docs à jour
**Priority:** P2
**Updated:** 2026-12-10 13:15

Pas de CI ; `make lint` ignore internal/ ; binaire de 14 Mo committé 177 fois ; docs périmées (agent 11, lipgloss seule dépendance) ; worktree d'agent du 12/11 oublié.

### Plan

- Fait : .github/workflows/ci.yml, make lint sur internal/, --update et install.sh sur les releases, docs, worktree retiré, git gc (505 → 131 Mo).
- Reste : pousser, vérifier le premier passage de la CI et la première release, mettre à jour chaque machine, puis retirer le binaire du dépôt.

---
