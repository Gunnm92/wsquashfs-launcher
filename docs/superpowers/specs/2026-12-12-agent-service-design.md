# Agent démarré par systemd (Big Picture) — conception courte

**Tâche :** TASK-029. **Approuvé le :** 2026-12-12.

## Intention
En Big Picture, l'agent du Steam Deck ne tourne pas, et le manager ne peut pas synchroniser les sauvegardes. Il faut que le Deck soit joignable dès qu'il est allumé, quel que soit le mode.

## Constat
- L'agent est démarré par l'icône (`trayEnsureAgent`), elle-même lancée par l'autostart de la session de bureau (`~/.config/autostart`).
- Big Picture ne lit pas cet autostart : ni icône, ni agent.
- L'ancien socket systemd (`wsquashfs-agent.socket` + `.service`) a été retiré parce qu'il gardait le port ouvert à chaque session. `removeAgentUnits` le supprime encore (`--setup`, `--agent stop`).

## Approches
1. **Service systemd utilisateur facultatif** (retenue). `--agent on|off`, activé seulement sur le Deck. Le gestionnaire systemd de l'utilisateur tourne aussi en Big Picture.
2. Lanceur ajouté comme « jeu non-Steam » : il faut le lancer à la main à chaque fois. Écartée.
3. Agent démarré au lancement d'un jeu : il n'est joignable que pendant les parties. Écartée.

## Conception
- `wsquashfs-launcher --agent on` écrit `~/.config/systemd/user/wsquashfs-launcher-agent.service`, puis `systemctl --user daemon-reload` et `enable --now`.
- `--agent off` fait `disable --now`, retire le fichier, puis `daemon-reload`.
- Contenu de l'unité :
  - `ExecStart=<lanceur> --agent run log` ;
  - `Restart=on-failure` et `RestartSec=30` ;
  - sortie ajoutée au journal de l'agent (`StandardOutput=append:`) ;
  - `WantedBy=default.target`.
- Le nom de l'unité diffère de l'ancien `wsquashfs-agent.service` : `removeAgentUnits` (lancé par `--setup`) n'y touche donc pas.
- `--agent run`, quand un agent tourne déjà (lancé par l'icône), sort en code 0 avec un message. Pas d'échec, donc pas de relance en boucle par systemd.
- Unité installée : `--agent` fait `systemctl --user start`, `--agent stop` fait `systemctl --user stop` (puis l'arrêt direct si un agent lancé avant `--agent on` tourne encore). L'icône, qui appelle ces deux commandes, passe donc par systemd sans changement de son côté. L'unité reste activée, et l'agent revient au démarrage suivant.
- Sans unité (SteamBox, aibox, toute machine sans systemd utilisateur) : comportement inchangé, l'icône lance l'agent directement.
- `--agent on` sonde d'abord `systemctl --user show-environment` : sans gestionnaire systemd utilisateur, refus clair et rien n'est écrit. Si l'activation échoue, l'unité est retirée.
- `--agent status` indique si le démarrage par systemd est actif.
- Sécurité : c'est le même agent (TLS épinglé, jeton), et l'icône le démarre déjà à chaque session de bureau. Rien de nouveau n'est exposé ; l'activation reste un choix explicite par machine.

## Non-buts
- Pas d'activation automatique selon le matériel.
- Pas de réglage depuis le manager.
- Pas de retour au socket.

## À vérifier sur le Deck
`--agent on`, redémarrage en Big Picture, puis le manager joint le Deck.
