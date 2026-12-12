package savesync

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// bracketed : passages (...) et [...] (sans imbrication), retirés avant tout le reste.
var bracketed = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]`)

// techCore : règle du nom technique sans préfixe de système. Vide : "jeu" + 8 hex du SHA-256 du nom
// tel que donné.
func techCore(name string) string {
	s := bracketed.ReplaceAllString(name, "")
	s = strings.Map(unicode.ToLower, s)
	var b strings.Builder
	for _, r := range norm.NFKD.String(s) {
		// Les marques de voisement du kana (U+3099, U+309A) sont des Mn mais font la lettre (ゼ = セ + marque) :
		// gardées ici, recomposées par NFC plus bas.
		if unicode.Is(unicode.Mn, r) && r != '\u3099' && r != '\u309a' {
			continue
		}
		b.WriteRune(r)
	}
	var keep strings.Builder
	for _, r := range norm.NFC.String(b.String()) {
		if unicode.IsLetter(r) || unicode.Is(unicode.Nd, r) {
			keep.WriteRune(unicode.ToLower(r))
		}
	}
	b = keep
	if b.Len() == 0 {
		sum := sha256.Sum256([]byte(name))
		return "jeu" + hex.EncodeToString(sum[:])[:8]
	}
	return b.String()
}

// TechName : nom technique d'un jeu, clé de ses contextes (sauvegardes, préfixe...). Le système ""
// ou "win" n'ajoute rien ; sinon le nom technique du système est collé devant. Règle commune avec le
// manager (contract/cases/names.yaml, table tech).
func TechName(name, system string) string {
	if system == "" || system == "win" {
		return techCore(name)
	}
	return techCore(system) + techCore(name)
}
