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
