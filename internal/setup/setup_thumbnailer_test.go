package setup

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Ligne Exec du .thumbnailer, exécutée comme le font tumbler et KIO (Dolphin),
// avec des noms à espaces, apostrophe et joker : l'illustration sort telle
// quelle ; une image sans illustration échoue (miniature par défaut).
func TestThumbnailerExtractsCover(t *testing.T) {
	old := env
	t.Cleanup(func() { env = old })
	env = Env{CoverPath: ".wsquashfs/cover"}
	cover := []byte("\x89PNG\r\n\x1a\njaquette")
	img := filepath.Join(t.TempDir(), "Jeu d'essai.wsquashfs")
	src := filepath.Join(t.TempDir(), "src")
	_ = os.MkdirAll(filepath.Join(src, ".wsquashfs"), 0o755)
	_ = os.WriteFile(filepath.Join(src, ".wsquashfs", "cover"), cover, 0o644)
	bare := filepath.Join(t.TempDir(), "nu.wsquashfs")
	for out, dir := range map[string]string{img: src, bare: t.TempDir()} {
		if _, err := exec.LookPath("mksquashfs"); err != nil {
			t.Skip("mksquashfs absent")
		}
		if b, err := exec.Command("mksquashfs", dir, out, "-noappend", "-quiet", "-no-progress").CombinedOutput(); err != nil {
			t.Fatalf("mksquashfs : %v %s", err, b)
		}
	}
	var execLine string
	for _, l := range strings.Split(thumbnailerContent(), "\n") {
		if strings.HasPrefix(l, "Exec=") {
			execLine = strings.TrimPrefix(l, "Exec=")
		}
	}
	if !strings.Contains(thumbnailerContent(), "MimeType=application/x-wsquashfs;") || execLine == "" {
		t.Fatalf("fichier .thumbnailer incomplet :\n%s", thumbnailerContent())
	}
	// tumbler : %i et %o remplacés par des chemins quotés, puis découpage par
	// g_shell_parse_argv (sans développement de $) et lancement sans shell.
	tumbler := func(in, out string) *exec.Cmd {
		args := gShellParseArgv(strings.NewReplacer("%i", shellQuote(in), "%o", shellQuote(out)).Replace(execLine))
		return exec.Command(args[0], args[1:]...)
	}
	// KIO 6.32 (Dolphin) : QProcess::splitCommand puis %i et %o remplacés
	// dans chaque argument, programme lancé sans shell.
	kio := func(in, out string) *exec.Cmd {
		args := qtSplitCommand(execLine)
		for i := range args {
			args[i] = strings.NewReplacer("%i", in, "%o", out).Replace(args[i])
		}
		return exec.Command(args[0], args[1:]...)
	}
	for name, mk := range map[string]func(string, string) *exec.Cmd{"tumbler": tumbler, "KIO": kio} {
		run := func(in string) ([]byte, error) {
			out := filepath.Join(t.TempDir(), "mini a'b *.png")
			if err := mk(in, out).Run(); err != nil {
				return nil, err
			}
			return os.ReadFile(out)
		}
		if got, err := run(img); err != nil || !bytes.Equal(got, cover) {
			t.Errorf("%s, illustration : %q (%v)", name, got, err)
		}
		if _, err := run(bare); err == nil {
			t.Errorf("%s, image sans illustration : succès inattendu", name)
		}
	}
}

// qtSplitCommand : découpage de QProcess::splitCommand (Qt 6) — espaces
// séparateurs, guillemets doubles seulement, trois guillemets de suite pour
// un guillemet littéral ; l'apostrophe n'a rien de spécial.
func qtSplitCommand(s string) []string {
	var args []string
	var cur strings.Builder
	inQuote, quoteCount, has := false, 0, false
	for _, r := range s {
		if r == '"' {
			quoteCount++
			if quoteCount == 3 {
				quoteCount = 0
				cur.WriteRune('"')
			}
			has = true
			continue
		}
		if quoteCount > 0 {
			if quoteCount == 1 {
				inQuote = !inQuote
			}
			quoteCount = 0
		}
		if !inQuote && (r == ' ' || r == '\t') {
			if has || cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
			continue
		}
		cur.WriteRune(r)
		has = true
	}
	if quoteCount == 1 {
		inQuote = !inQuote
	}
	if has || cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

// gShellParseArgv : découpage de g_shell_parse_argv (GLib) — apostrophes
// littérales, guillemets doubles où \ n'échappe que $ ` " \ et le saut de
// ligne, \ hors guillemets ; aucun développement ($, jokers).
func gShellParseArgv(s string) []string {
	var args []string
	var cur strings.Builder
	has := false
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case r == ' ' || r == '\t' || r == '\n':
			if has {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
		case r == '\'':
			has = true
			for i++; i < len(rs) && rs[i] != '\''; i++ {
				cur.WriteRune(rs[i])
			}
		case r == '"':
			has = true
			for i++; i < len(rs) && rs[i] != '"'; i++ {
				if rs[i] == '\\' && i+1 < len(rs) && strings.ContainsRune("$`\"\\\n", rs[i+1]) {
					i++
				}
				cur.WriteRune(rs[i])
			}
		case r == '\\' && i+1 < len(rs):
			has = true
			i++
			cur.WriteRune(rs[i])
		default:
			has = true
			cur.WriteRune(r)
		}
	}
	if has {
		args = append(args, cur.String())
	}
	return args
}

// shellQuote : argument quoté pour /bin/sh (apostrophes internes échappées).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
