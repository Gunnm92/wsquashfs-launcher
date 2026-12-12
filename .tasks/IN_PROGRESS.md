# In Progress

## TASK-027: Agent 16 : suppression définitive des sauvegardes (DELETE /v1/saves/tar?discard=1)
**Priority:** P1
**Updated:** 2026-12-12 01:57

Pour les archives de sauvegardes du manager : suppression sans archive de sécurité, et suppression des archives d'effacement existantes du jeu. Plan : ../wsquashfs-manager/docs/superpowers/plans/2026-12-12-archives-sauvegardes.md (Task 1). Branche feat/archives-sauvegardes.

### Plan

- savesDelete : discard=1 → pas d'ArchiveLocal, RemoveFiles puis DropBackups ; réponse avec dropped.
- backup.go : dropBackups(name) par backupNameRe (nom exact).
- agentVersion 16 ; contrat : paramètre discard (x-since-agent 16), SavesDeleteReply.dropped.
- Tests : sync_http_test.go, backup_test.go. Pas de publication sans accord.

---
## TASK-014: Intégration continue, distribution par les Releases GitHub, docs à jour
**Priority:** P2
**Updated:** 2026-12-10 13:15

Pas de CI ; `make lint` ignore internal/ ; binaire de 14 Mo committé 177 fois ; docs périmées (agent 11, lipgloss seule dépendance) ; worktree d'agent du 12/11 oublié.

### Plan

- Fait : .github/workflows/ci.yml, make lint sur internal/, --update et install.sh sur les releases, docs, worktree retiré, git gc (505 → 131 Mo).
- Reste : pousser, vérifier le premier passage de la CI et la première release, mettre à jour chaque machine, puis retirer le binaire du dépôt.

---
