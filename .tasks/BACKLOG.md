# Backlog

## TASK-053: Synchro : « Réseau local uniquement » affiché même quand elle passe par Internet
**Priority:** P3 | **Tags:** sync, texte
**Updated:** 2026-12-22 12:11

Constat du 22/12/2026 dans le journal de l'agent du Steam Deck : la synchro au réveil, faite avec le manager par son adresse publique, se termine par « Réseau local uniquement. Versions écartées en cas de conflit : … ». La phrase est fausse depuis l'adresse publique du manager (TASK-049).

À faire :
- `internal/savesync/sync_cmd.go`, fin de `syncRun` : retirer « Réseau local uniquement », garder le dossier des versions écartées ;
- même fonction : revoir le sous-titre « réseau local » et le message « injoignable (éteinte ou hors du réseau local) » quand la machine est le manager ;
- mettre à jour `tests/expected.out` (scénarios sync-*).

Texte seulement, aucun changement de comportement. À joindre à la prochaine modification du lanceur, sans publier une version juste pour ça.

---
