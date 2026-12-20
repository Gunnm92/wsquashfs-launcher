# Backlog

## TASK-041: Premier lancement sur une machine : partir de la sauvegarde du manager
**Priority:** P1 | **Tags:** sync, sauvegardes
**Updated:** 2026-12-20 21:55

But : reprendre une partie sur n'importe quelle plateforme. Aujourd'hui, un jeu installé sur une nouvelle machine démarre sans sauvegarde : le joueur repart de zéro, et sa sauvegarde vide entre en concurrence avec les autres (cas Professor Layton, 20/12/2026).

**À décider avec l'utilisateur** (la décision du 15-16/11 était « pas de récupération au lancement ») :
- soit le manager envoie la sauvegarde à l'installation du jeu par l'agent ;
- soit le lanceur, au **premier** lancement seulement (aucune sauvegarde locale pour ce jeu), demande la version du manager, sans bloquer si le manager est injoignable ;
- dans tous les cas, jamais par-dessus une sauvegarde locale existante.

Tests : jeu jamais lancé + version au manager → sauvegarde présente avant le démarrage ; manager injoignable → lancement normal, rien d'envoyé ensuite comme référence (voir la tâche du manager).

---
