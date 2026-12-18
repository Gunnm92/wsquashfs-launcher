# In Progress

## TASK-032: --trial répond toujours « busy » quand le tray tourne
**Priority:** P2 | **Tags:** trial, bug
**Updated:** 2026-12-18 15:30

`wsquashfs-launcher --trial <jeu>` renvoie `"error": "busy"` alors qu'aucun jeu ne tourne, dès que `--tray run` est actif (toujours le cas dans SteamBox).

**Constat (18/12/2026, SteamBox) :** seuls `--tray run` et `--agent run log` tournaient ; l'essai a été refusé aussitôt.

**Cause probable (lecture du code) :** `launchesGame` (`cmd/wsquashfs-launcher/trial.go`) liste les actions qui ne lancent pas de jeu. `agent` y figure, pas `tray` : `launcherRunning()` prend donc le tray pour un jeu en cours.

**À faire :**
- vérifier le nom d'action que `parseArgs` donne à `--tray run`, puis l'ajouter à la liste ;
- vérifier si d'autres actions sans jeu manquent aussi ;
- ajouter un test : `--tray run` n'est pas un jeu, un lancement normal en reste un ;
- vérifier dans SteamBox que `--trial` démarre avec le tray actif.

### Plan

- `launchesGame` : `--tray`, `--stop` et `--complete` ne comptent plus comme un jeu ; tests ajoutés.
- Reste : vérifier dans SteamBox que `--trial` démarre avec l'icône active (pas encore fait).

---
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
