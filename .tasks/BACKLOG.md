# Backlog

## TASK-002: OptiScaler : dxgi.dll plante à l'initialisation de Tempest Rising (code 99)
**Priority:** P2 | **Tags:** optiscaler, wine
**Updated:** 2026-12-06 12:23

Constaté le 06/12/2026 : avec OPTISCALER=1 (réglage du dossier `roms/win/_defaults.autorun`), Tempest Rising s'arrête dès le démarrage :

```
→ OptiScaler v0.9.5 : dxgi.dll (menu : Inser) ; fichiers du jeu gardés : amd_fidelityfx_dx12.dll
017c:err:module:loader_init "dxgi.dll" failed to initialize, aborting
017c:err:module:loader_init Initializing dlls for L"S:\\Tempest\\Binaries\\Win64\\Tempest-Win64-Shipping.exe" failed, status e06d7363
✗ Jeu terminé (code : 99)
```

Sans OptiScaler, le jeu démarre. Le jeu tournait avec OptiScaler le 06/12 vers 01 h. Rien n'a changé depuis dans la configuration : `_defaults.autorun` date du 24/11, le binaire OptiScaler du 16/11, l'`OptiScaler.ini` du jeu (couche de sauvegardes) du 05/12 13:54, et le lanceur du 05/12 11:14. Proton est proton-cachyos-11.0-20261015-slr dans les deux cas. SteamBox a été redémarré entre-temps : piste du pilote NVIDIA ou de l'image.

e06d7363 = exception C++ levée pendant le DllMain d'OptiScaler. Pistes :
- relancer avec `LogToFile=true` / `LogLevel=0` dans l'`OptiScaler.ini` du jeu (`~/.local/share/wsquashfs/saves/Tempest Rising/Tempest/Binaries/Win64/`) pour avoir OptiScaler.log ;
- comparer avec un autre jeu sous OptiScaler, pour savoir si tout est touché ou seulement Tempest Rising ;
- vérifier le nvngx.dll / _nvngx.dll recopiés dans system32 au démarrage (13:14:21) et le `FSR4=1` ignoré (pas de carte AMD).

---
