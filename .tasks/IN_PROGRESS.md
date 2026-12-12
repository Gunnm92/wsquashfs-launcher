# In Progress

## TASK-029: Agent joignable en Big Picture sur le Steam Deck
**Priority:** P3 | **Tags:** agent, steamdeck
**Updated:** 2026-12-12 16:04

En Big Picture, l'agent du Deck n'est pas joignable : le manager reçoit « Connection refused » sur le port 8790, alors que le Deck est bien sur le réseau. En mode Bureau, l'agent répond normalement, une à deux minutes après l'ouverture de la session.

Constaté le 2026-12-12 : toujours injoignable après plusieurs minutes en Big Picture.

Cause probable, à confirmer sur le Deck :
- L'agent est démarré par l'icône de notification (`trayEnsureAgent`).
- Cette icône n'est lancée qu'à l'ouverture d'une session de bureau, par `~/.config/autostart/wsquashfs-launcher-tray.desktop`.
- En Big Picture, ni l'icône ni l'agent ne tournent. À vérifier sur le Deck (`ps`, journal tray.log / agent).

Piste : démarrer l'agent par un service systemd **utilisateur**, facultatif et activé seulement sur le Deck.
- Contrepartie : le port est ouvert dès le démarrage. L'installation l'évite aujourd'hui (`RemoveAgentUnits` retire les anciennes unités), donc l'activation doit rester un choix explicite, et `--setup` ne doit pas retirer cette unité facultative.
- Il faut éviter d'avoir deux agents en même temps (icône et service) : voir `agentSrv().Running()`.
- Le Deck est presque toujours hors ligne : quand il est injoignable, c'est reporté, jamais compté comme un échec.

### Plan

Conception : docs/superpowers/specs/2026-12-12-agent-service-design.md (approuvée le 2026-12-12).
- Branche feat/agent-service.
- `--agent run` sort en code 0 si un agent tourne déjà (test d'abord). Ainsi systemd ne le relance pas en boucle quand l'icône l'a démarré.
- `--agent on|off` (internal/agent) :
  - unité `wsquashfs-launcher-agent.service` : ExecStart `<lanceur> --agent run log`, Restart=on-failure, RestartSec=30, sortie ajoutée à agent.log, WantedBy=default.target ;
  - commandes daemon-reload et enable/disable --now ;
  - chemin du lanceur quoté pour systemd ;
  - tests avec un faux systemctl.
- `--agent status` signale le démarrage par systemd. `removeAgentUnits` (`--setup`) ne touche pas à cette unité : test.
- Doc : README, docs/agent.md, aide et complétion.
- Vérification réelle sur le Deck par l'utilisateur : `--agent on`, redémarrage en Big Picture, puis le manager le joint.

---
## TASK-014: Intégration continue, distribution par les Releases GitHub, docs à jour
**Priority:** P2
**Updated:** 2026-12-10 13:15

Pas de CI ; `make lint` ignore internal/ ; binaire de 14 Mo committé 177 fois ; docs périmées (agent 11, lipgloss seule dépendance) ; worktree d'agent du 12/11 oublié.

### Plan

- Fait : .github/workflows/ci.yml, make lint sur internal/, --update et install.sh sur les releases, docs, worktree retiré, git gc (505 → 131 Mo).
- Reste : pousser, vérifier le premier passage de la CI et la première release, mettre à jour chaque machine, puis retirer le binaire du dépôt.

---
