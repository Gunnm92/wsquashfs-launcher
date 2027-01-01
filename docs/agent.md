# Agent pour wsquashfs-manager

L'agent expose à wsquashfs-manager les opérations du lanceur sur la machine de
jeu : état (`--doctor`), essai chronométré (`--trial`), maintenance (liste,
démontage, nettoyage, sauvegardes) et runners installés. Il fait partie du
lanceur (`wsquashfs-launcher --agent`) : aucun Python, aucun `openssl`.

## Associer une machine

Le code d'association `wsq://SECRET@HÔTE:PORT#EMPREINTE` est **à usage unique** : il
ne sert qu'à une association, et seulement pendant la durée d'attente de `--pair`
(10 min). Chaque machine associée reçoit son **propre jeton durable** ; les machines
ont toutes les mêmes droits (sauvegardes, images, essais, maintenance).

1. Sur la machine de jeu : `wsquashfs-launcher --pair roms /chemin/roms`
   (initialise certificat et dossiers roms/, affiche le code, puis attend
   l'association).
2. Dans wsquashfs-manager (Réglages → Machine de jeu → Agent réseau), coller le
   code `wsq://…` et cliquer sur **Associer**. Le manager vérifie que le
   certificat correspond au code : aucune comparaison manuelle. Pour la
   réserve de sauvegardes du manager, même code dans Réglages → Sauvegardes ;
   entre machines, `wsquashfs-launcher --sync wsq://…` sur l'autre machine.

L'association est un échange : la machine qui a le code appelle `POST /v1/pair`
(secret du code en `Authorization`, identifiant de sa machine en `X-Wsq-Machine`),
et reçoit son jeton durable en réponse. Le code est retiré à cet usage.

`--pair` attend l'association (la route `POST /v1/pair` écrit `last-pair.json`),
puis se ferme : « Associé : <nom> (<adresse>) ». Une requête authentifiée d'une
machine déjà associée ne termine pas `--pair`. Sans agent en marche, il sert un
agent temporaire, arrêté après l'association ; avec un agent déjà lancé
(`--agent`), il s'appuie sur lui. Ctrl-C annule (code 130), 10 min sans
association : code 1. Dans tous les cas de fin, le code en attente (`pair.json`)
est retiré. Un code expiré, déjà utilisé ou faux : 401 (« relancer --pair »).

- `--pair reset` : retire **toutes** les machines associées (révocation générale),
  le dit, puis attend une nouvelle association comme `--pair`.
- `--pair forget <machine>` : retire la machine dont le nom (sans tenir compte de
  la casse) ou l'identifiant est donné, affiche le résultat, et se termine sans
  association. Effet immédiat : son jeton est refusé à la requête suivante, agent
  en marche ou non. Machine inconnue : erreur avec la liste des noms.
- `wsquashfs-launcher --agent status` liste les machines associées (nom, date).

## Lancer l'agent

- `wsquashfs-launcher --agent` lance l'agent en arrière-plan et rend la main ;
  `--agent stop` l'arrête (le port est fermé), `--agent status` dit s'il tourne
  (pid, port, journal). L'arrêt (`--agent stop`, SIGTERM, Ctrl-C) est propre :
  le port se ferme tout de suite, les requêtes en cours ont 3 s pour finir,
  puis elles sont coupées (un envoi de sauvegardes coupé ne remplace rien). Le journal est `~/.local/state/wsquashfs/agent.log`
  (une ligne datée par requête, avec la raison d'un refus ; au-delà de 5 Mio il passe dans `agent.log.old`).
- **Rien ne le démarre tout seul sans l'avoir demandé** : aucun port ouvert en
  dehors de `--pair` (le temps de l'association), d'un `--agent` lancé à la main
  ou par l'icône (`--tray`, à l'ouverture d'une session de bureau), et du service
  de `--agent on`.
- `wsquashfs-launcher --agent on` : démarrage par un service systemd utilisateur
  (`~/.config/systemd/user/wsquashfs-launcher-agent.service`, `--agent run log`,
  relancé seulement après un plantage), à chaque démarrage de la machine, sans
  session de bureau : pour le Steam Deck en Big Picture, où l'icône ne démarre
  pas. C'est le même agent (TLS épinglé, jeton). Une fois le service installé,
  `--agent` et `--agent stop` (donc aussi l'icône) passent par
  `systemctl --user start|stop` au lieu de lancer ou d'arrêter l'agent eux-mêmes :
  systemd reste seul maître du processus. Sans le service (machine sans systemd
  utilisateur, ou service non demandé), rien ne change : l'icône lance l'agent
  directement. `--agent on` refuse sans systemd utilisateur et n'écrit rien. Un
  agent déjà en marche est gardé : le service sort sans erreur. `--agent stop`
  l'arrête jusqu'au démarrage suivant ; `--agent off` retire le service ;
  `--agent status` le signale. `--pair` et `--agent` initialisent l'agent
  (certificat ; les jetons n'existent que par machine associée) s'il ne l'est
  pas. Un agent sans machine associée tourne et refuse tout sauf `POST /v1/pair`.
  Les unités systemd des anciennes versions
  (`wsquashfs-agent.socket`, qui gardait le port ouvert à chaque session) sont
  retirées par `--agent`, `--agent stop`, `--setup` et `--update` ;
  `--agent status` les signale tant qu'elles sont là.
- `wsquashfs-launcher --agent run [log]` : premier plan, pour le
  débogage. `log` trace chaque requête (méthode, chemin, code, durée), sans
  jamais écrire le jeton.

## Sécurité

- HTTPS uniquement, TLS 1.3 ; certificat auto-signé ECDSA P-256 (10 ans), dont
  l'empreinte SHA-256 est dans le code d'association.
- Un jeton durable de 32 octets par machine associée (`Authorization: Bearer`).
  L'agent ne garde que son SHA-256 (`token_sha256`) : jamais le jeton en clair.
  Le jeton ne vaut que pour sa machine : un en-tête `X-Wsq-Machine` différent de
  l'identifiant de la machine du jeton est refusé (401). Les jetons sont comparés à
  temps constant, agent.json relu à chaque requête (un `forget` ou `reset` prend
  effet tout de suite).
- Le code d'association n'est gardé que par son empreinte (`pair.json`, droits 600) :
  usage unique, expiration, un mauvais secret ne le consomme pas.
- Aucune commande fournie par le client : chaque route correspond à une action
  fixe. Les images sont des chemins relatifs à un dossier roms/ configuré ; les
  liens qui sortent de ces dossiers sont refusés. Les runners ne sont lus que
  s'ils sont installés sur la machine.
- Les réglages communs écrits par `PUT /v1/config/defaults` ne contiennent pas de
  commande : `CMD`, `PRE`, `ATTACH` et `ATTACH_PROCESS` sont refusés (422) ; ils
  se règlent sur la machine même ou dans le jeu.
- Une machine associée reste une machine de confiance : elle peut installer une
  image de jeu, donc le programme que cette image lance. N'associer que les siennes.
- Un seul essai à la fois (409 sinon).

## Configuration

`~/.config/wsquashfs/agent/` :

- `agent.json` : port, dossiers roms/, processus de session, `games_dir` ; `machines`,
  une entrée par machine associée : `{"id", "name", "token_sha256", "paired"}`. Pas de
  champ `token` : un ancien fichier qui en a un se lit sans erreur, le champ disparaît
  à la prochaine écriture (et son jeton ne donne plus accès : les associations sont
  à refaire une fois).
- `pair.json` (droits 600) : code d'association en attente, `{"secret_sha256", "expires"}`.
  Écrit par `--pair`, retiré à l'usage, à l'expiration constatée et à la fin de `--pair`.
- `last-pair.json` (droits 600) : dernière association réussie, `{"at", "addr", "id", "name"}`.
- `cert.pem`, `key.pem` (droits 600).

## Contrat

Le contrat du dialogue entre l'agent et wsquashfs-manager est [`contract/agent-api.yaml`](../contract/agent-api.yaml)
(OpenAPI 3.1, schémas JSON Schema 2020-12). C'est la source de vérité des routes, en-têtes, codes de
réponse, formats JSON et versions minimales (`x-since-agent`) ; ce document ne les répète que pour
l'usage. `info.version` du contrat est `agentVersion` (`GET /v1/info`). Les tests Go valident les
réponses de l'agent et ce que `--sync` envoie à un pair contre ce fichier (`internal/contracttest`,
`internal/agent/contract_test.go`, `cmd/wsquashfs-launcher/contract_test.go`) ; le manager en garde une
copie (`make contract` dans son dépôt) et valide les siens. Changer une route, un champ ou la version :
modifier le contrat dans le même commit, puis recopier la copie du manager.

## Routes

| Route | Rôle |
|---|---|
| `POST /v1/pair` | association (hors du contrôle de jeton), voir ci-dessous |
| `GET /v1/info` | version, machine, utilisateur, dossiers roms/, `os` (ID de `/etc/os-release`, `linux` par défaut), `games_dir` (dossier d'installation effectif), `games_dir_set` (choix manuel en vigueur), `manager` (empreinte du manager déclaré, `""` sinon), `manager_ui` (adresse de son interface reçue avec la déclaration, `""` si inconnue : le manager se redéclare), `manager_public` (son adresse publique, reçue de même, agent 22) et `auto` (synchro automatique avec le manager, `--sync auto on` : envoi à la sortie d'un jeu, réception de sa version la plus récente), `build` (version du lanceur : 12 premiers caractères de l'empreinte SHA-256 du binaire, `""` si inconnue), `playing` (jeux en cours : `[{game, since}]`, début en secondes Unix ; une session dont le jeu ne tourne plus n'apparaît pas) et `controllers` (manettes physiques branchées : `[{kind, name, bus}]`, `kind` parmi `dualsense`, `playstation`, `xbox`, `steam`, `nintendo`, `gamepad`, `bus` `usb`, `bluetooth` ou `""` ; les manettes virtuelles (Steam Input, uhid) sont exclues). Ces trois champs sont lus au moment de la requête, rien n'est scruté en continu |
| `GET /v1/doctor[?refresh=1]` | rapport `--doctor json` (mis en cache 5 min) |
| `GET /v1/config` | réglages du manager : modèle des défauts (`defaults.autorun` machine) et modèle partiel d'OptiScaler.ini (`optiscaler.ini` machine), chacun avec son `sha` (`null` si absent), OptiScaler installé (version, `template` = son OptiScaler.ini), cartes NVIDIA/AMD, variables `WSQUASHFS_*` (sans TOKEN, SECRET, KEY, PASS dans le nom) et, depuis l'agent 13, `hardware` : cartes graphiques (`/sys/class/drm` : fournisseur, ID PCI, intégrée ou non), modèle de la machine (DMI, `Valve` `Jupiter`/`Galileo` pour un Steam Deck), `fsync` (noyau 5.16 ou plus) et composants présents (dxvk-nvapi, couche Reflex), pour les profils de la page Configuration du manager |
| `PUT /v1/config/defaults`, `PUT /v1/config/optiscaler` `{text, base_sha}` | écrit le modèle (écriture atomique) ; `base_sha` : empreinte lue (409 si le fichier a changé) ; texte vide : fichier supprimé ; 422 avec le numéro de la ligne fautive (défauts : aussi pour `CMD`, `PRE`, `ATTACH`, `ATTACH_PROCESS`) ; 64 Kio au plus |
| `POST /v1/trial` `{rel, duration}` | essai : rapport `--trial` et capture (base64) |
| `POST /v1/maintenance` `{action, rel?}` | voir la table ci-dessous |
| `POST /v1/update` | met à jour le lanceur (`--update` : binaire publié, vérifié par son empreinte SHA-256 et son en-tête ELF, rien n'est remplacé sinon), puis relance l'agent sur le nouveau binaire (même processus) si la version a changé. Réponse `{code, output, before, after, restart}` (`code` : celui de `--update`, `-1` si interrompu). 409 pendant un envoi d'image ou une autre mise à jour |
| `GET /v1/runner/list?path=` | fichiers d'un runner installé |
| `GET /v1/runner/tar?path=` | runner en tar (liens conservés) |

Toutes les routes sauf `POST /v1/pair` exigent un jeton de machine associée (401
« jeton refusé » sinon).

### Association (`POST /v1/pair`)

- En-têtes : `Authorization: Bearer <secret du code>` ; `X-Wsq-Machine: <identifiant>`
  obligatoire et valide (400 sinon).
- Corps JSON, 4096 octets au plus : `{"name": "<nom de la machine>"}`. Nom nettoyé
  (espaces de bord et caractères de contrôle retirés, 64 caractères au plus) ; vide :
  l'adresse du client. 413 au-delà de 4096 octets.
- Sous un verrou : `pair.json` absent, illisible ou expiré (il est alors retiré) ;
  secret différent (comparé à temps constant) : **401**
  `{"detail": "code d'association expiré ou déjà utilisé : relancer --pair"}`. Un
  mauvais secret ne consomme pas le code.
- Succès : `pair.json` est retiré d'abord (usage unique ; s'il ne peut l'être, 500 et
  rien n'est délivré) ; un jeton durable est créé ; l'entrée de même identifiant de
  `agent.json` est remplacée, ou ajoutée ; `last-pair.json` est écrit ; réponse **200**
  `{"token": "<jeton durable>", "host": "<nom d'hôte de l'agent>", "version": "<version du protocole>"}`.
  C'est la seule fois où le jeton sort de l'agent.
- 404 : la machine qui s'associe a un lanceur trop ancien (`--update` là-bas).
### Installation des images (`/v1/games/*`)

wsquashfs-manager installe une image `.wsquashfs` sur la machine de jeu et la désinstalle, par
ces routes (`internal/agent/games.go`). Toutes exigent le jeton ; aucune ne sort du dossier d'installation.

**Dossier autorisé** : l'agent n'installe que dans un dossier `roms` déclaré dans `agent.json`, ou l'un
de ses sous-dossiers, une fois les liens symboliques résolus (`filepath.EvalSymlinks`, puis comparaison
de préfixe avec séparateur). Partout ailleurs, HOME compris : 400. Un dossier déclaré mais absent
(partage non monté) et la racine `/` sont écartés. Les dossiers `roms` ne se déclarent que sur la
machine (`--setup roms DOSSIER...`, ou `--pair roms DIR` pendant l'association) : aucune route ne les change.
L'agent relit ce réglage à chaque demande : pas de redémarrage. `--setup roms` sans dossier les affiche.

**Dossier d'installation** : `games_dir` dans `agent.json` (choix manuel, défini par
`POST /v1/games/dir`) ; vide, il est détecté : parmi les dossiers `roms` et leurs sous-dossiers
(3 niveaux), sans suivre les liens et en ignorant les dossiers cachés, celui qui contient directement
le plus de fichiers `.wsquashfs` ; à égalité, le premier par ordre alphabétique ; sans image, `win/` du
premier dossier `roms` s'il existe, sinon ce dossier. Le résultat est gardé sans limite de durée ;
la recherche ne repart qu'à un événement : démarrage de l'agent, dossiers `roms` changés, retour à la
détection, dossier trouvé disparu, ou `GET /v1/games/list?refresh=1` quand il n'a ni image ni envoi en cours.
Elle tourne à part, une à la fois : les routes `/v1/games/*` l'attendent, et `GET /v1/info` rend
`games_dir` vide après 1 s d'attente. L'agent ne crée aucun dossier.

| Route | Rôle |
|---|---|
| `GET /v1/games/list` | `{dir, set, free, games: [{name, size, mtime}], parts: [{name, size}], folders: [{name, mtime}]}` : images installées, envois en cours (`.wsquashfs.part`) et, depuis l'agent 14, dossiers de jeu `*.pc` (nom et date, contenu non parcouru) ; depuis l'agent 15, `system` (sous-dossier du dossier `roms` où se trouve `dir`) et `others: [{system, name}]`, les jeux des autres sous-dossiers directs des dossiers `roms`, relus avec `?refresh=1` seulement ; depuis l'agent 19, `versions: true` et, pour chaque image et dossier, `version` (`GAME_VERSION`, `""` si elle n'est pas renseignée), lue en arrière-plan une fois puis quand les fichiers changent, absente tant qu'elle n'est pas lue ; `free` en octets (dossier absent : espace du premier parent existant, listes vides) |
| `POST /v1/games/dir` `{dir}` | choisit le dossier (absolu, existant, dans un dossier `roms` : 400 sinon) ; `{"dir": ""}` revient à la détection. Réponse `{dir, set}` |
| `GET /v1/games/part?name=` | `{part_size, installed, size}` : taille de l'envoi en cours (0 sans envoi), image installée ou non et sa taille |
| `PUT /v1/games/file?name=&offset=` | en-tête `X-Wsq-Total-Size` (taille totale de l'image). Ajoute le corps au `<nom>.part`. Réponse `{part_size}`. 409 `{detail: "décalage", part_size}` si `offset` n'est pas la taille reçue (reprendre là) ; 409 `déjà installé` ; 409 `envoi en cours` (un envoi à la fois par nom) ; 507 `{detail: "espace insuffisant", free}` si l'espace ne couvre pas le reste plus 1 Gio ; 413 si le corps dépasse le total |
| `POST /v1/games/commit` `{name, size, sha256}` | valide le `.part` : 404 sans envoi, 409 `{detail: "taille", part_size}` si la taille diffère, 422 `empreinte incorrecte, envoi à refaire` (le `.part` est supprimé), 409 `déjà installé`, sinon renommage en image installée. Réponse `{name, size}` |
| `DELETE /v1/games/file?name=` | supprime l'image installée et son `.part` ; 409 `jeu monté ou en cours` si le jeu tourne, est monté ou verrouillé. Réponse `{removed}` |
| `POST /v1/games/rename` `{from, to, folder}` (depuis l'agent 18) | renomme l'image installée (ou le dossier `<nom>.pc` si `folder`) et déplace le contexte du jeu (sauvegardes, identité, synchro) de `from` vers `to` ; 409 `jeu monté ou en cours` si l'un des deux noms tourne, est monté ou verrouillé, `cible déjà présente`, `contexte déjà présent sous la nouvelle clé` (rien n'est modifié) ; 400 nom refusé. Réponse `{renamed, moved, already, from_key, to_key}` (`renamed` faux si rien n'était installé ; `already` vrai si la copie était déjà renommée sous `to`, cible de bon type : 200, fichiers non touchés) ; depuis l'agent 20, le raccourci Steam du jeu suit le nouveau fichier |

`name` est un nom de fichier seul (`Jeu.wsquashfs`) dont la tige passe le contrôle des noms de
jeu : sinon 400. Une coupure pendant un envoi laisse le `.part` avec ce qui a été reçu : on reprend
avec `GET /v1/games/part`, puis `PUT` à partir de `part_size`.

### Jeux ajoutés à Steam (depuis l'agent 20)

Raccourcis « jeux non-Steam » du compte connecté en dernier, et leurs images (`internal/steam`, routes dans
`internal/agent/steam.go`). Le client ne donne qu'un nom de jeu du dossier d'installation, un titre et des
images : ni chemin, ni commande.

| Route | Rôle |
|---|---|
| `GET /v1/steam` | `{present, running, playing, restarting, relaunch, managed_by, error, shortcuts: [{name, title, appid, pending, art}]}` : seulement les jeux du dossier d'installation ; un jeu ajouté par Steam ROM Manager est reconnu (programme : le lanceur ; argument : ce fichier) |
| `POST /v1/steam/shortcut` `{name, title}` | ajoute le jeu, ou change son nom affiché, et le range dans la collection « WSquash » ; numéro calculé comme Steam ROM Manager, jamais changé ensuite. Réponse `{appid, state}` |
| `PUT /v1/steam/art?name=&kind=` | une image PNG ou JPEG (16 Mo au plus) ; `kind` : `cover`, `banner`, `hero`, `logo`, `icon` |
| `DELETE /v1/steam/shortcut?name=` | retire le raccourci, ses images et sa place dans la collection ; `{removed, state}` |
| `POST /v1/steam/restart` | ferme Steam, fait les demandes en attente, le laisse revenir ; 409 pendant un jeu, 504 s'il ne se ferme pas |

- **Écriture** : `shortcuts.vdf` n'est jamais écrit pendant que Steam est ouvert (il le réécrirait). La demande
  est gardée dans `steam.json` (dossier de l'agent), `state` vaut `pending`, et l'agent la fait à la fermeture de
  Steam, ou à son propre démarrage s'il le trouve fermé. Il ne guette Steam que s'il reste une demande.
- **Sécurité du fichier** : l'ancien est gardé en `shortcuts.vdf.wsquashfs.bak` (pas remplacé pendant 10 min : c'est le fichier d'avant une série d'ajouts), le nouveau le remplace en une fois.
  Les autres raccourcis et les champs inconnus sont recopiés tels quels. Un fichier qui ne serait pas réécrit à
  l'octet près est laissé intact (409, avec la raison).
- **Collection « WSquash »** (`internal/steam/collection.go`) : créée au premier ajout ; une collection de ce nom
  déjà faite à la main sert telle quelle, et si l'on renomme la nôtre dans Steam, elle reste suivie. Comme Steam
  le fait : son nom va dans `cloudstorage/cloud-storage-namespace-1.json` (envoyé au compte, donc commun à tous
  les clients), ses jeux dans `localconfig.vdf` (propres à la machine). Vide, elle n'est pas supprimée : elle le
  serait pour tout le compte. Un jeu qu'on en sort à la main n'y revient ni par une image ni par un renommage.
  Les deux fichiers ont leur `.wsquashfs.bak` ; une forme inconnue est laissée intacte, le jeu est ajouté quand
  même et `error` (`GET /v1/steam`) dit pourquoi la collection n'a pas suivi.
- **Relance** : Steam a 10 s pour revenir seul (mode Jeu du Steam Deck), sinon l'agent le relance avec ses
  arguments et ses variables d'origine, dans sa propre unité systemd si la session en a une. Ouvert par
  EmulationStation, ES-DE, Moonshine ou Sunshine, il est fermé sans être relancé (`managed_by`).

### Maintenance (`POST /v1/maintenance`)

Table fermée (`maintenanceActions` dans `internal/agent/actions.go`), contrat commun avec
wsquashfs-manager (version de l'agent : **20**, route `GET /v1/info`).

| `action` | Lanceur | `rel` (image du jeu) |
|---|---|---|
| `list` | `--list` | interdit |
| `umount` | `--umount` | interdit |
| `clean` | `--clean` | interdit |
| `save` | `--save <image>` | **obligatoire** (sinon 400 « --save attend un jeu ») |
| `saves` | `--saves` (tous les jeux) | interdit |
| `sync` | `--sync [image]` | facultatif |
| `sync-status` | `--sync status` | interdit |

Un `rel` interdit renvoie 400 « <action> ne prend pas de jeu » ; une action absente de la
table renvoie 400. `rel` est résolu comme une image des dossiers roms/.

Réponse : `{"action": "<action>", "code": <code de sortie du lanceur>, "output": "<sortie>"}`.
`code` vaut `-1` si le lanceur n'a pas pu démarrer ou a été interrompu par le délai ; le motif
est alors ajouté à `output`. Le manager tient un code différent de 0 pour un échec.

### Synchro des sauvegardes (`--sync`)

Depuis l'agent 17, `GET /v1/saves/list` donne pour chaque jeu `name` (nom du dossier de sauvegardes : la clé technique), `label` (nom d'affichage) et `appid` (facultatif). Tout paramètre `game` (routes `/v1/saves/tar`, corps de `POST /v1/saves/state`) accepte la clé technique ou un nom d'affichage : l'agent le résout vers la clé (« Split Fiction » atteint `saves/splitfiction`) avant de toucher au disque. Les noms `dossier:<nom>` et `switch:<TitleID>` restent tels quels, un nom invalide reste refusé (400).

Ces routes servent la synchro manuelle des sauvegardes entre machines (commande
`--sync` dans `internal/savesync/sync_cmd.go` ; cœur dans `sync.go`, client dans `sync_http.go`, même dossier). Elles exigent l'en-tête `X-Wsq-Machine` (identifiant
aléatoire de la machine cliente, 400 sinon, et celui de la machine du jeton, 401 sinon) : l'état de synchro est tenu par
machine, dans `savesDir/.sync/<identifiant>/<jeu>.json`. Le périmètre est celui de
`--save` / `--saves` (sous users/, sans caches ni comptes système ; le profil commun `Public` en fait partie depuis l'agent 14, sous son nom). La liste des jeux
(`GET /v1/saves/list`) est celle de `--sync` (`Syncer.Names`, `internal/savesync/sync_extra.go`) : jeux (overlay, copie de
travail et mise de côté du mode copy), plus les **dossiers déclarés** (`dossier:<nom>`) et les **jeux
Switch d'Eden** (`switch:<TitleID>`). Ces deux-là sont des dossiers simples, copiés tels quels (pas de
profil Wine, pas d'en-tête `X-Wsq-Profile`) ; leur `label` dans la liste est le nom lisible (nom du
dossier, « Switch · <nom du jeu> » : cache de la liste d'Eden, sinon `gamelist.xml` puis noms de fichiers
`Nom [TitleID]…` des dossiers de ROM d'Eden et de `switch/`, `switch2/` des roms de l'agent, sinon le TitleID). Une machine
où l'entrée n'existe pas (dossier non déclaré, Eden absent) répond 404 sur `tar` et `state`, et n'est
jamais modifiée. Un jeu Switch est refusé (409) tant qu'Eden tourne.

| Route | Rôle |
|---|---|
| `GET /v1/saves/list` | jeux à sauvegardes (`fingerprint`, `content` : empreinte de contenu, indépendante des dates (sha256 des chemins et des hash de fichiers), `""` si un fichier est illisible ; `newest` : plus récente date, `size` : taille totale en octets) et état enregistré pour cette machine. Depuis l'agent 17, `name` est le nom du dossier de sauvegardes (la clé technique), `label` le nom d'affichage (nom de l'identité du jeu, sinon la clé ; pour `dossier:` et `switch:`, le nom lisible) et `appid` (facultatif) le numéro Steam de l'identité |
| `GET /v1/saves/tar?game=` | archive tar.gz du périmètre (en-têtes `X-Wsq-Fingerprint`, `X-Wsq-Profile`) ; 404 sans sauvegarde |
| `PUT /v1/saves/tar?game=` | remplace le périmètre par l'archive (2 Gio max, 413 sinon) ; une archive sans fichier est refusée (« archive vide »), et une archive qui dépasse 4 Gio décompressés aussi : dans les deux cas rien n'est modifié (la même garde vaut à la réception côté client) ; si la version locale a changé depuis la dernière synchro avec cette machine, elle est archivée dans le dossier backups d'abord (réponse `archived`). Dossier déclaré ailleurs mais pas ici (`dossier:<nom>`) : déclaré à la réception avec le chemin de l'en-tête `X-Wsq-Dir` (à partir de HOME, encodé en pourcentage ; 400 s'il sort de HOME, 404 sans en-tête) ; la liste donne ce chemin dans `dir` |
| `POST /v1/saves/state` `{game, fingerprint}` | enregistre l'empreinte commune après une réception (409 si le jeu a changé entre-temps) |
| `GET /v1/saves/dirs` | dossiers déclarés `{dirs:[{name,path}], eden}`, chemins à partir de HOME (`eden` : dossier d'Eden détecté, `""` sinon) |
| `PUT /v1/saves/dirs` `{name, path}` | déclare (ou remplace, même nom) un dossier à synchroniser : chemin à partir de HOME (`.local/share/x`, aussi `~/…` ou absolu sous HOME ; HOME exclu), qui peut ne pas exister encore ; nom : lettres, chiffres, espace, `_` et `-` (48 au plus) ; 400 sinon. Répond la liste |
| `DELETE /v1/saves/dirs?name=` | retire la déclaration, les fichiers restent (404 nom inconnu). Répond la liste |
| `PUT /v1/saves/manager` `{name, url, public, token, fingerprint, ui}` | déclare le manager (wsquashfs-manager) comme pair `manager` de cette machine : `url` en `https://hôte:port` (port obligatoire, sans chemin), `token` (lettres, chiffres, `_`, `-`), `fingerprint` (64 caractères hexadécimaux, certificat épinglé). `public` facultatif (agent 22) : adresse publique du manager, même forme que `url`, essayée par le lanceur quand `url` ne mène pas au manager (rien n'y répond, ou un autre certificat). `ui` facultatif : adresse http(s) de son interface web, ouverte par « Ouvrir le manager » de `--tray`. Remplace le manager déclaré précédemment, les autres machines restent. Réponse `{manager, auto}` ; 400 avec `detail` sinon |
| `DELETE /v1/saves/tar?game=` | supprime les sauvegardes du jeu sur cette machine : le périmètre est archivé d'abord dans le dossier backups (réponse `archived`, en 500 sans rien supprimer si l'archivage échoue) ; seuls les fichiers du périmètre partent, puis les dossiers devenus vides (caches et fichiers hors périmètre restent) ; l'état de synchro de la machine appelante pour ce jeu est effacé (réponse `removed`, nombre de fichiers). Sans sauvegarde : 200 `removed: 0`, rien d'archivé. `&discard=1` (agent 16, suppression définitive : le manager garde sa copie) : pas d'archive de sécurité, et les archives d'effacement existantes du jeu sont supprimées (réponse `dropped`), même sans sauvegarde |

Empreinte de contenu : l'envoi au manager porte aussi l'en-tête `X-Wsq-Content` (même valeur que `content`). Deux copies de même contenu mais de dates différentes ont la même empreinte de contenu : la synchro les tient pour à jour (pas de faux conflit). Absente (ancien agent) ou vide, seule `fingerprint` compte. Les hash de fichiers sont gardés en mémoire (chemin, taille, date).

Règle du conflit (comme Unison et le manager) : si un seul côté a changé depuis la dernière synchro, il gagne, sauf si sa partie pèse moins de la moitié de l'autre, ou s'il n'en a plus : conflit (au-dessus de la moitié, un jeu qui fait tourner ses sauvegardes automatiques maigrit sans rien perdre) ; sans état connu des deux côtés (première synchro), règle de la taille de la partie : la copie qui contient une partie gagne sur une copie sans partie, sinon la plus lourde, à moins de 10 % d'écart la plus récente, à date égale c'est un conflit ; taille inconnue (agent < 21) : conflit, jamais la date seule (la remplacée est archivée dans le dossier backups). Taille, date et contenu de la partie ne comptent ni journaux ni caches (`contract/cases/save-noise.yaml`) ; la liste les donne dans `game_size`, `game_newest`, `game_content` (agent 21). Une copie sans partie face à une copie qui en a ne la remplace jamais (conflit). Si les deux ont changé, `--sync` ne tranche pas : rien n'est écrasé, la ligne du jeu indique « conflit : à départager » et la copie locale est envoyée au manager déclaré, qui la range comme version de conflit ; l'utilisateur départage dans le manager.

Poussée du manager (synchro automatique active sur la machine) : le manager envoie aussi sa version la plus récente aux machines en retard, par `PUT /v1/saves/tar` puis `POST /v1/saves/state`, sous son identifiant (`X-Wsq-Machine`). Elle n'est envoyée que si la machine n'a pas de partie non envoyée ; sinon le conflit se règle dans le manager. L'agent doit tourner (`--agent`) pour recevoir. Un jeu en cours répond 409 et la poussée est retentée à la fin de la partie. Une fois reçue, la version n'est pas renvoyée au manager à la sortie du jeu.

Un jeu verrouillé (lancé, monté, en maintenance) répond 409 `jeu en cours`. Le jeu n'est verrouillé que le temps de lire ou de remplacer ses fichiers, pas pendant le transfert (10 min au plus) : une machine mise en veille au milieu n'empêche pas de le lancer. Lancé pendant une réception, il répond 409 et rien n'est remplacé.

## Activité envoyée au manager

Une machine qui a un manager déclaré (`PUT /v1/saves/manager`) lui signale ses parties, par
`POST /v1/events` sur l'adresse du manager (même jeton, même identifiant `X-Wsq-Machine`, même
certificat épinglé que la synchro automatique) :

- `{event: "start", game, at, controllers}` au lancement, sans retarder le jeu ;
- `{event: "exit", game, at, started, code}` à la sortie, après la synchro automatique, attendu 5 s au plus ;
  sans `code` quand le lanceur est arrêté par un signal (session de streaming fermée). S'il est tué sans
  pouvoir l'envoyer, l'agent le fait : le noyau le prévient (inotify) quand le verrou du jeu est refermé ;
- `{event: "online", at}` (version 23, sans jeu) quand l'agent commence à écouter, et à la sortie de
  veille, après la synchro que l'agent lance lui-même : le manager envoie alors ce qui attendait cette machine.

Rien d'autre : pas d'interrogation périodique, ni d'un côté ni de l'autre. Manager éteint,
injoignable ou trop ancien (404) : rien n'est affiché, le jeu n'est pas touché. Seul le lancement
normal est signalé (pas `--exec`, `--prepare`, `--mount`).
