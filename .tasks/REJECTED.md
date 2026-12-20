# Rejected

## TASK-043: Bootstrapper EOS (WaitForExit=0) : jeu tué à la sortie du lanceur Epic sous Wine
**Priority:** P3 | **Tags:** bug, wine
**Updated:** 2026-12-20 22:03

**Constat (20/12/2026, Deck, wine-tkg 11.21) :** Professor Layton and the New World of Steam quitte en ~8 s, code 0, sans erreur. `LaytonGame.exe` est le bootstrapper EOS : `LaytonGame.ini` contient `ApplicationPath=L5LT_UE\Binaries\Win64\LaytonGame-Win64-Shipping.exe` et `WaitForExit=0`. Il place le jeu dans un job object puis quitte. Trace `+relay` : le jeu meurt 2 ms après `KERNEL32.ExitProcess` du bootstrapper. L'erreur `hid:udev_bus_init UDEV monitor creation failed` est sans rapport (présente aussi sur les jeux qui marchent).

Vérifié : avec `CMD=L5LT_UE/Binaries/Win64/LaytonGame-Win64-Shipping.exe` dans une surcharge `.autorun`, le jeu tourne (D3D12, steam_api64, EOSSDK chargés). Sous Proton (SteamBox), le bootstrapper fonctionne.

**À décider après la tâche umu-run :** si Proton suffit sur toutes les machines, rien à faire. Sinon, reconnaître ce bootstrapper (exe + `.ini` au même nom avec `ApplicationPath=` et `WaitForExit=0`) et lancer directement la cible.

L'utilisateur s'en occupe (20/12).

### Plan

Close le 20/12 sans changement : sous Proton (TASK-042), le bootstrapper EOS fonctionne sur le Deck avec la commande d'origine. Plus lieu d'être (décision de l'utilisateur).

---
