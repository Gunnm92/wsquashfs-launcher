// Package systemd : écriture des valeurs dans les unités systemd posées par le lanceur.
package systemd

import "strings"

// Exec : chemin d'exécutable pour ExecStart= (% et $ y sont développés par systemd).
func Exec(path string) string {
	return quote(strings.ReplaceAll(path, "$", "$$"))
}

// Env : affectation pour Environment= ($ n'y est pas développé).
func Env(key, value string) string {
	return quote(key + "=" + value)
}

func quote(s string) string {
	s = strings.ReplaceAll(s, "%", "%%")
	if !strings.ContainsAny(s, " \t\"\\'") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
