package steam

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Formes relevées dans un vrai compte : une collection de l'utilisateur, une supprimée, une d'un autre genre.
const (
	cloudJSON = `[["GameReleased",{"key":"GameReleased","timestamp":1758927513,"value":"{\"apps\":[],\"n\":1}","version":"4267"}],` +
		`["user-collections.srm-V1NxdWFzaA==",{"key":"user-collections.srm-V1NxdWFzaA==","timestamp":1795209000,"is_deleted":true,"version":"4429"}],` +
		`["user-collections.uc-RM*+iQ",{"key":"user-collections.uc-RM*+iQ","timestamp":1797127583,"value":"{\"id\":\"uc-RM*+iQ\",\"name\":\"Été <3\",\"added\":[440],\"removed\":[]}","version":"4536"}]]`
	localVDF = "\"UserLocalConfigStore\"\n{\n\t\"Broadcast\"\n\t{\n\t\t\"user-collections\"\t\t\"leurre\"\n\t}\n\t\"WebStorage\"\n\t{\n" +
		"\t\t\"\"\t\t\"clé vide\"\n\t\t\"Autre\"\t\t\"{\\\"chemin\\\":\\\"C:\\\\\\\\x\\\",\\\"accolade\\\":\\\"}\\\"}\"\n@\t\t\"Fin\"\t\t\"1\"\n\t}\n\t\"Son\"\n\t{\n\t\t\"v\"\t\t\"2\"\n\t}\n}\n"
	localLine = "\t\t\"user-collections\"\t\t\"{\\\"uc-RM*+iQ\\\":{\\\"id\\\":\\\"uc-RM*+iQ\\\",\\\"added\\\":[3638318625],\\\"removed\\\":[]}}\"\n"
)

// library : un compte dont la bibliothèque a déjà été ouverte. line : ligne user-collections, ou "".
func library(t *testing.T, line string) User {
	t.Helper()
	u, err := fakeSteam(t).User()
	if err != nil {
		t.Fatal(err)
	}
	write(t, u.cloud(".json"), cloudJSON)
	write(t, u.cloud(".modified.json"), `["autre"]`)
	write(t, u.localConfig(), strings.Replace(localVDF, "@", line, 1))
	return u
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// shelf : « nom → jeux non-Steam » de chaque collection, comme Steam les relit (nom : partie du compte ;
// jeux : partie de la machine).
func shelf(t *testing.T, u User) map[string][]uint32 {
	t.Helper()
	local := map[string]struct{ Added []uint32 }{}
	if value, start, end, err := webStorage(read(t, u.localConfig()), localKey); err != nil {
		t.Fatal(err)
	} else if start != end {
		if err := json.Unmarshal([]byte(value), &local); err != nil {
			t.Fatal(err)
		}
	}
	var entries [][2]json.RawMessage
	if err := json.Unmarshal([]byte(read(t, u.cloud(".json"))), &entries); err != nil {
		t.Fatal(err)
	}
	out := map[string][]uint32{}
	for _, e := range entries {
		var key string
		var v struct{ Value string }
		var c struct{ ID, Name string }
		_, _ = json.Unmarshal(e[0], &key), json.Unmarshal(e[1], &v)
		if strings.HasPrefix(key, cloudPrefix) && v.Value != "" {
			if err := json.Unmarshal([]byte(v.Value), &c); err != nil || key != cloudPrefix+c.ID {
				t.Fatalf("collection %s : %+v %v", key, c, err)
			}
			out[c.Name] = local[c.ID].Added
		}
	}
	return out
}

func TestCollectCreatesLikeSteam(t *testing.T) {
	u := library(t, localLine)
	if err := u.Collect([]uint32{4014883244, 7, 7}, nil); err != nil {
		t.Fatal(err)
	}
	if got := shelf(t, u); len(got) != 2 || !slices.Equal(got["WSquash"], []uint32{4014883244, 7}) || !slices.Equal(got["Été <3"], []uint32{3638318625}) {
		t.Fatalf("collections : %v", got)
	}
	// Les entrées d'avant sont intactes ; la nouvelle attend son envoi au compte.
	if got := read(t, u.cloud(".json")); !strings.HasPrefix(got, strings.TrimSuffix(cloudJSON, "]")+`,["user-collections.wsquashfs",{`) ||
		!strings.Contains(got, `"strMethodId":"union-collections"`) || strings.Contains(got, "4014883244") {
		t.Errorf("fichier du compte : %s", got)
	}
	if got := read(t, u.cloud(".modified.json")); got != `["autre","user-collections.wsquashfs"]` {
		t.Errorf("à envoyer : %s", got)
	}
	// Le reste de localconfig.vdf est recopié à l'octet près, et l'ancien gardé.
	before := strings.Replace(localVDF, "@", localLine, 1)
	after := read(t, u.localConfig())
	head, tail, _ := strings.Cut(before, localLine)
	if !strings.HasPrefix(after, head) || !strings.HasSuffix(after, tail) || strings.Count(after, "\n") != strings.Count(before, "\n") {
		t.Errorf("localconfig.vdf : %s", after)
	}
	if read(t, u.localConfig()+backupExt) != before || read(t, u.cloud(".json")+backupExt) != cloudJSON {
		t.Error("sauvegarde absente")
	}
	// Deuxième fois : rien à écrire.
	cloud := read(t, u.cloud(".json"))
	if err := u.Collect([]uint32{7}, nil); err != nil || read(t, u.localConfig()) != after || read(t, u.cloud(".json")) != cloud {
		t.Errorf("jeu déjà rangé : %v", err)
	}
}

func TestCollectWithoutLocalEntry(t *testing.T) {
	u := library(t, "") // aucun jeu non-Steam rangé jusqu'ici
	if err := u.Collect([]uint32{7}, nil); err != nil {
		t.Fatal(err)
	}
	if got := shelf(t, u); !slices.Equal(got["WSquash"], []uint32{7}) {
		t.Fatalf("collections : %v", got)
	}
	after := read(t, u.localConfig())
	i := strings.Index(after, "\n\t\t\"user-collections\"\t\t\"{")
	j := i + 1 + strings.Index(after[i+1:], "\n")
	if i < 0 || after[:i]+after[j:] != strings.Replace(localVDF, "@", "", 1) {
		t.Errorf("localconfig.vdf : %s", after)
	}
}

func TestCollectReusesAndEmpties(t *testing.T) {
	u := library(t, localLine)
	// Une collection de ce nom, quelle que soit la casse, sert telle quelle.
	write(t, u.cloud(".json"), strings.Replace(cloudJSON, "Été <3", "wsquash", 1))
	cloud := read(t, u.cloud(".json"))
	if err := u.Collect([]uint32{7}, nil); err != nil {
		t.Fatal(err)
	}
	if got := shelf(t, u); len(got) != 1 || !slices.Equal(got["wsquash"], []uint32{3638318625, 7}) {
		t.Fatalf("collections : %v", got)
	}
	// Retrait : seulement les jeux demandés ; vide, la collection reste (elle vaut pour tout le compte).
	if err := u.Collect(nil, []uint32{7, 99}); err != nil {
		t.Fatal(err)
	}
	if got := shelf(t, u); !slices.Equal(got["wsquash"], []uint32{3638318625}) {
		t.Fatalf("après un retrait : %v", got)
	}
	if err := u.Collect(nil, []uint32{3638318625}); err != nil {
		t.Fatal(err)
	}
	if got := shelf(t, u); len(got) != 1 || len(got["wsquash"]) != 0 || strings.Contains(read(t, u.localConfig()), "uc-RM") {
		t.Fatalf("après le dernier retrait : %v", got)
	}
	if read(t, u.cloud(".json")) != cloud {
		t.Error("collection de l'utilisateur réécrite")
	}
}

func TestCollectRenamedOrDeletedInSteam(t *testing.T) {
	u := library(t, "")
	if err := u.Collect([]uint32{7}, nil); err != nil {
		t.Fatal(err)
	}
	// Renommée dans Steam : toujours la même.
	write(t, u.cloud(".json"), strings.Replace(read(t, u.cloud(".json")), "WSquash", "Mes jeux", 1))
	if err := u.Collect([]uint32{8}, nil); err != nil {
		t.Fatal(err)
	}
	if got := shelf(t, u); len(got) != 2 || !slices.Equal(got["Mes jeux"], []uint32{7, 8}) {
		t.Fatalf("renommée : %v", got)
	}
	// Supprimée dans Steam : un retrait ne la recrée pas, un ajout si, plus récente que la suppression.
	deleted := `[["user-collections.wsquashfs",{"key":"user-collections.wsquashfs","timestamp":9000000000,"is_deleted":true,"version":"5"}]]`
	write(t, u.cloud(".json"), deleted)
	if err := u.Collect(nil, []uint32{7}); err != nil || read(t, u.cloud(".json")) != deleted {
		t.Fatalf("retrait, collection supprimée : %v", err)
	}
	if err := u.Collect([]uint32{9}, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, u.cloud(".json")); strings.Contains(got, "is_deleted") || !strings.Contains(got, `"timestamp":9000000001`) || strings.Count(got, `["user-collections.wsquashfs"`) != 1 {
		t.Errorf("recréée : %s", got)
	}
}

func TestCollectLeavesUnknownFormsAlone(t *testing.T) {
	good := strings.Replace(localVDF, "@", localLine, 1)
	for name, c := range map[string]struct{ cloud, modified, local string }{
		"compte tronqué":        {cloudJSON[:80], "[]", good},
		"compte d'autre forme":  {`{"a":1}`, "[]", good},
		"entrée d'autre forme":  {`[["a"]]`, "[]", good},
		"envois illisibles":     {cloudJSON, "{", good},
		"réglages tronqués":     {cloudJSON, "[]", good[:len(good)-4]},
		"texte non fermé":       {cloudJSON, "[]", good[:strings.Index(good, "removed")]},
		"sans WebStorage":       {cloudJSON, "[]", "\"UserLocalConfigStore\"\n{\n}\n"},
		"jeux illisibles":       {cloudJSON, "[]", strings.Replace(good, "3638318625", "oups", 1)},
		"numéro impossible":     {strings.Replace(cloudJSON, "Été <3", "WSquash", 1), "[]", strings.Replace(good, "3638318625", "-1", 1)},
		"réglages vides":        {cloudJSON, "[]", ""},
		"nom de bloc en valeur": {cloudJSON, "[]", "\"U\"\n{\n\t\"a\"\t\t\"WebStorage\"\n}\n"},
	} {
		u := library(t, "")
		write(t, u.cloud(".json"), c.cloud)
		write(t, u.cloud(".modified.json"), c.modified)
		write(t, u.localConfig(), c.local)
		if err := u.Collect([]uint32{7}, nil); err == nil {
			t.Errorf("%s : accepté", name)
		}
		if read(t, u.cloud(".json")) != c.cloud || read(t, u.cloud(".modified.json")) != c.modified || read(t, u.localConfig()) != c.local {
			t.Errorf("%s : fichier réécrit", name)
		}
	}
	// Bibliothèque jamais ouverte sur ce compte : dit, rien n'est créé.
	u, _ := fakeSteam(t).User()
	if err := u.Collect([]uint32{7}, nil); err == nil || len(names(t, filepath.Join(u.Dir, "config"))) != 1 {
		t.Errorf("sans bibliothèque : %v", err)
	}
	if err := u.Collect(nil, nil); err != nil {
		t.Errorf("rien à faire : %v", err)
	}
}
