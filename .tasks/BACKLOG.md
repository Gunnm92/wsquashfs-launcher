# Backlog

## TASK-030: Steam Deck mode Bureau : le jeu s'ouvre dans une petite fenêtre
**Priority:** P2 | **Tags:** bug, steamdeck
**Updated:** 2026-12-12 15:15

Sur le Steam Deck **en mode Bureau** (KDE Plasma), un jeu lancé par le lanceur s'affiche dans une petite fenêtre au lieu du plein écran. En Big Picture, le même jeu s'affiche normalement. Seul le Deck est concerné.

À examiner :
- Les réglages d'affichage passés à Wine/Proton : bureau virtuel, `winecfg` (taille du bureau), clés `Explorer\Desktops` du prefix, variables `WSQUASHFS_*`, et le modèle de défauts du manager pour cette machine. L'agent connaît le modèle « Valve Jupiter/Galileo » depuis l'agent 13.
- Le comportement de umu/Proton sous Big Picture et sous Plasma/KWin : ce qui fait le plein écran dans un cas et pas dans l'autre.
- La définition de l'écran du Deck (1280×800) face à la résolution que le jeu choisit.
- La mise à l'échelle Plasma sur le Deck, et Wayland ou X11 en mode Bureau.

Reproduire sur le Deck en mode Bureau, relever le journal du lancement, et comparer avec le même jeu en Big Picture.

---
## TASK-029: Agent joignable en Big Picture sur le Steam Deck
**Priority:** P3 | **Tags:** agent, steamdeck
**Updated:** 2026-12-12 15:15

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

---
