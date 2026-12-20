package savesync

// Tables de cas partagées avec le manager (contract/cases/) : les mêmes entrées, les mêmes résultats
// attendus des deux côtés. Les tests Python (backend/tests/test_contract_cases.py) lisent les mêmes
// fichiers.

import (
	"testing"

	"wsquashfs-launcher/internal/contracttest"
)

// caseSide : une machine d'un cas (client ou manager) : empreinte, date du plus récent, contenu, taille de
// la partie (absente : inconnue).
type caseSide struct {
	Fingerprint string `yaml:"fingerprint"`
	Newest      int64  `yaml:"newest"`
	Content     string `yaml:"content"`
	Size        *int64 `yaml:"size"`
}

// side : la machine du cas vue par decideSync, avec l'état commun `base`.
func (c caseSide) side(base string) syncSide {
	size := int64(-1)
	if c.Size != nil {
		size = *c.Size
	}
	return syncSide{FP: c.Fingerprint, State: base, Newest: c.Newest, Content: c.Content, Size: size}
}

type syncCase struct {
	Name    string   `yaml:"name"`
	Base    string   `yaml:"base"`
	Client  caseSide `yaml:"client"`
	Manager caseSide `yaml:"manager"`
	Expect  struct {
		Go      string `yaml:"go"`
		Manager string `yaml:"manager"`
	} `yaml:"expect"`
}

// goActions : vocabulaire des cas (sync-decisions.yaml) vers syncAction ; la correspondance avec le
// vocabulaire du manager est dans l'en-tête de la table.
var goActions = map[string]syncAction{
	"à jour":    syncUpToDate,
	"envoi":     syncSend,
	"réception": syncReceive,
	"conflit":   syncConflict,
}

// TestContractSyncDecisions : decideSync rend, pour chaque cas, l'action attendue (base commune aux
// deux côtés).
func TestContractSyncDecisions(t *testing.T) {
	var cases struct {
		Cases []syncCase `yaml:"cases"`
	}
	contracttest.LoadCases(t, "sync-decisions.yaml", &cases)
	if len(cases.Cases) < 20 {
		t.Fatalf("table trop courte : %d cas", len(cases.Cases))
	}
	for _, c := range cases.Cases {
		want, ok := goActions[c.Expect.Go]
		if !ok {
			t.Errorf("%s : action inconnue dans la table : %q", c.Name, c.Expect.Go)
			continue
		}
		got := decideSync(c.Client.side(c.Base), c.Manager.side(c.Base))
		if got != want {
			t.Errorf("%s : decideSync = %v, attendu %v (%q)", c.Name, got, want, c.Expect.Go)
		}
	}
}

// TestContractSaveNoise : fichiers hors partie (journaux, caches) et fichiers de partie.
func TestContractSaveNoise(t *testing.T) {
	var table struct {
		Noise []string `yaml:"noise"`
		Save  []string `yaml:"save"`
	}
	contracttest.LoadCases(t, "save-noise.yaml", &table)
	if len(table.Noise) < 10 || len(table.Save) < 8 {
		t.Fatalf("table trop courte : %d / %d", len(table.Noise), len(table.Save))
	}
	for _, rel := range table.Noise {
		if !IsNoiseFile(rel) {
			t.Errorf("%q : compté dans la partie, attendu hors partie", rel)
		}
	}
	for _, rel := range table.Save {
		if IsNoiseFile(rel) {
			t.Errorf("%q : hors partie, attendu dans la partie", rel)
		}
	}
}

// TestContractNames : noms de jeu, identifiants de machine et chemins de dossiers déclarés.
func TestContractNames(t *testing.T) {
	type list struct {
		Valid   []contracttest.Text `yaml:"valid"`
		Invalid []contracttest.Text `yaml:"invalid"`
	}
	var table struct {
		Games        list `yaml:"games"`
		Machines     list `yaml:"machines"`
		DossierPaths list `yaml:"dossier_paths"`
	}
	contracttest.LoadCases(t, "names.yaml", &table)
	check := func(what string, l list, ok func(string) bool) {
		t.Helper()
		for _, v := range l.Valid {
			if !ok(string(v)) {
				t.Errorf("%s : %q refusé, attendu valide", what, string(v))
			}
		}
		for _, v := range l.Invalid {
			if ok(string(v)) {
				t.Errorf("%s : %q accepté, attendu invalide", what, string(v))
			}
		}
	}
	check("jeu", table.Games, ValidGame)
	check("identifiant de machine", table.Machines, ValidID)
	check("dossier déclaré", table.DossierPaths, func(p string) bool { return checkDeclaredRel(p) == nil })
}

// TestContractLimits : taille maximale d'archive et format d'empreinte.
func TestContractLimits(t *testing.T) {
	var table struct {
		ArchiveMaxBytes int64 `yaml:"archive_max_bytes"`
		Fingerprint     struct {
			Pattern string   `yaml:"pattern"`
			Valid   []string `yaml:"valid"`
			Invalid []string `yaml:"invalid"`
		} `yaml:"fingerprint"`
	}
	contracttest.LoadCases(t, "limits.yaml", &table)
	if DefaultMaxBody != table.ArchiveMaxBytes {
		t.Errorf("DefaultMaxBody = %d, attendu %d (limits.yaml)", DefaultMaxBody, table.ArchiveMaxBytes)
	}
	if want := "^" + table.Fingerprint.Pattern + "$"; pairFPRe.String() != want {
		t.Errorf("pairFPRe = %q, attendu %q", pairFPRe.String(), want)
	}
	for _, fp := range table.Fingerprint.Valid {
		if !ValidFingerprint(fp) {
			t.Errorf("empreinte %q refusée, attendue valide", fp)
		}
	}
	for _, fp := range table.Fingerprint.Invalid {
		if ValidFingerprint(fp) {
			t.Errorf("empreinte %q acceptée, attendue invalide", fp)
		}
	}
}

type techCase struct {
	Name   string `yaml:"name"`
	System string `yaml:"system"`
	Key    string `yaml:"key"`
}

func loadTechCases(t *testing.T) []techCase {
	t.Helper()
	var table struct {
		Tech []techCase `yaml:"tech"`
	}
	contracttest.LoadCases(t, "names.yaml", &table)
	if len(table.Tech) < 12 {
		t.Fatalf("table tech trop courte : %d cas", len(table.Tech))
	}
	return table.Tech
}

// TestTechNameCases : TechName rend la clé attendue pour chaque cas de la table tech.
func TestTechNameCases(t *testing.T) {
	for _, c := range loadTechCases(t) {
		if got := TechName(c.Name, c.System); got != c.Key {
			t.Errorf("TechName(%q, %q) = %q, attendu %q", c.Name, c.System, got, c.Key)
		}
	}
}

// TestTechNameIdempotent : une clé déjà calculée (préfixe compris) se retrouve telle quelle, système "".
func TestTechNameIdempotent(t *testing.T) {
	for _, c := range loadTechCases(t) {
		if got := TechName(c.Key, ""); got != c.Key {
			t.Errorf("TechName(%q, \"\") = %q, attendu %q (idempotence)", c.Key, got, c.Key)
		}
	}
}
