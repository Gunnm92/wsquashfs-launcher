package steam

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exempleVDF : un raccourci de Steam ROM Manager, un autre étranger au lanceur avec des champs inconnus.
func exempleVDF() []byte {
	var b bytes.Buffer
	str := func(k, v string) { b.WriteString("\x01" + k + "\x00" + v + "\x00") }
	num := func(k string, v ...byte) { b.WriteString("\x02" + k + "\x00"); b.Write(v) }
	b.WriteString("\x00shortcuts\x00")
	b.WriteString("\x000\x00")
	num("appid", 1, 2, 3, 0x84)
	str("appname", "Ride 6")
	str("exe", `"/opt/bin/wsquashfs-launcher"`)
	str("StartDir", "/opt/bin")
	str("icon", "/x/grid/2214789633_icon.ico")
	str("LaunchOptions", "\t\"/jeux/Ride 6.wsquashfs\"")
	num("LastPlayTime", 9, 9, 9, 9)
	b.WriteString("\x00tags\x00")
	str("0", "WSquash")
	b.WriteString("\x08\x08")
	b.WriteString("\x001\x00")
	num("appid", 7, 7, 7, 0x87)
	str("AppName", "Émulateur")
	str("Exe", `"/usr/bin/autre"`)
	b.WriteString("\x07Inconnu\x00\x01\x02\x03\x04\x05\x06\x07\x08")
	b.WriteString("\x00tags\x00\x08\x08")
	b.WriteString("\x08\x08")
	return b.Bytes()
}

func TestParseRoundTrip(t *testing.T) {
	data := exempleVDF()
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Bytes(); !bytes.Equal(got, data) {
		t.Fatalf("relu puis réécrit différemment :\n%q\n%q", got, data)
	}
	if n := len(f.Entries()); n != 2 {
		t.Fatalf("%d raccourcis, attendu 2", n)
	}
}

// Vrais fichiers, hors du dépôt : WSQ_SHORTCUTS=dossier.
func TestParseRealFiles(t *testing.T) {
	dir := os.Getenv("WSQ_SHORTCUTS")
	if dir == "" {
		t.Skip("WSQ_SHORTCUTS absent")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.vdf"))
	for _, p := range files {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Parse(data)
		if err != nil {
			t.Fatalf("%s : %v", p, err)
		}
		if !bytes.Equal(f.Bytes(), data) {
			t.Fatalf("%s : relu puis réécrit différemment", p)
		}
		n, calcules := 0, 0
		for _, e := range f.Entries() {
			if e.Image("wsquashfs-launcher") != "" {
				n++
				if AppID(strings.Trim(e.node.string("exe"), `"`), e.Title()) == e.ID() {
					calcules++
				}
			}
		}
		t.Logf("%s : %d raccourcis, %d du lanceur, %d numéros retrouvés", filepath.Base(p), len(f.Entries()), n, calcules)
	}
}

func TestParseRefusesDamagedFile(t *testing.T) {
	good := exempleVDF()
	for name, data := range map[string][]byte{
		"tronqué":          good[:len(good)-9],
		"octets en trop":   append(bytes.Clone(good), 'x'),
		"type inconnu":     []byte("\x00shortcuts\x00\x55cle\x00\x08\x08"),
		"pas un raccourci": []byte("bonjour"),
		"autre racine":     []byte("\x00autre\x00\x08\x08"),
	} {
		if _, err := Parse(data); !errors.Is(err, ErrFormat) {
			t.Errorf("%s : erreur %v, attendu ErrFormat", name, err)
		}
	}
}

func TestParseEmpty(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("\x00shortcuts\x00\x08\x08")} {
		f, err := Parse(data)
		if err != nil || len(f.Entries()) != 0 {
			t.Fatalf("%q : %v", data, err)
		}
		if string(f.Bytes()) != "\x00shortcuts\x00\x08\x08" {
			t.Fatalf("fichier vide : %q", f.Bytes())
		}
	}
}

func TestAddUpdateRemoveKeepOthers(t *testing.T) {
	f, _ := Parse(exempleVDF())
	before := f.Entries()
	autre := string(before[1].node.bytes())
	e := f.Add(Shortcut{ID: 0x90000001, Title: "Wreckfest 2", Exe: "/opt/bin/wsquashfs-launcher", Image: "/jeux/Wreckfest 2.pc", Icon: "/x/i.png"})
	if e.ID() != 0x90000001 || e.Title() != "Wreckfest 2" || e.Image("wsquashfs-launcher") != "/jeux/Wreckfest 2.pc" {
		t.Fatalf("ajout : %d %q %q", e.ID(), e.Title(), e.Image("wsquashfs-launcher"))
	}
	g, err := Parse(f.Bytes())
	if err != nil || len(g.Entries()) != 3 {
		t.Fatalf("après ajout : %v", err)
	}
	for _, want := range []string{"\x01exe\x00\"/opt/bin/wsquashfs-launcher\"\x00", "\x01LaunchOptions\x00\"/jeux/Wreckfest 2.pc\"\x00",
		"\x01StartDir\x00/opt/bin\x00", "\x010\x00WSquash\x00", "\x02AllowOverlay\x00\x01\x00\x00\x00"} {
		if !strings.Contains(string(g.Entries()[2].node.bytes()), want) {
			t.Errorf("champ absent : %q", want)
		}
	}
	ride := g.Entries()[0]
	ride.SetTitle("RIDE 6")
	ride.SetIcon("/x/nouvelle.png")
	ride.SetImage("/jeux/Ride 6 (2026).wsquashfs")
	if ride.ID() != 0x84030201 || ride.Title() != "RIDE 6" || ride.Icon() != "/x/nouvelle.png" || ride.Image("wsquashfs-launcher") != "/jeux/Ride 6 (2026).wsquashfs" {
		t.Fatal("mise à jour du raccourci")
	}
	if !strings.Contains(string(ride.node.bytes()), "\x02LastPlayTime\x00\x09\x09\x09\x09") {
		t.Error("dernière partie perdue")
	}
	g.Remove(ride)
	if n := len(g.Entries()); n != 2 {
		t.Fatalf("%d raccourcis après retrait", n)
	}
	// Renuméroté depuis 0 ; le contenu de l'autre raccourci n'a pas changé.
	if got := string(g.Entries()[0].node.bytes()); got != strings.Replace(autre, "\x001\x00", "\x000\x00", 1) {
		t.Errorf("autre raccourci modifié :\n%q\n%q", got, autre)
	}
}

func TestImageArgument(t *testing.T) {
	cases := []struct{ exe, options, want string }{
		{`"/opt/bin/wsquashfs-launcher"`, `"/jeux/A B.wsquashfs"`, "/jeux/A B.wsquashfs"},
		{`/opt/bin/wsquashfs-launcher`, `--debug '/jeux/A B.pc'`, "/jeux/A B.pc"},
		{`"/opt/bin/wsquashfs-launcher" "/jeux/C.wsquashfs"`, ``, "/jeux/C.wsquashfs"},
		{`"/opt/bin/wsquashfs-launcher"`, `FOO=1 %command% /jeux/C\ D.wsquashfs`, "/jeux/C D.wsquashfs"},
		{`"/opt/bin/ws"`, `"/jeux/C.wsquashfs"`, ""},
		{`"/usr/bin/autre"`, `"/jeux/C.wsquashfs"`, ""},
		{`"/opt/bin/wsquashfs-launcher"`, `--list`, ""},
	}
	for _, c := range cases {
		f, _ := Parse(nil)
		e := f.Add(Shortcut{ID: 1, Title: "x", Exe: "x", Image: "x"})
		e.node.setString("exe", c.exe)
		e.node.setString("LaunchOptions", c.options)
		if got := e.Image("wsquashfs-launcher"); got != c.want {
			t.Errorf("%s %s : %q, attendu %q", c.exe, c.options, got, c.want)
		}
	}
}

func TestAppID(t *testing.T) {
	// Même calcul que Steam ROM Manager : crc32 de l'exécutable entre guillemets suivi du nom.
	if got := AppID("/home/default/.local/bin/wsquashfs-launcher", "Ride 6"); got != 2461697675 {
		t.Errorf("numéro %d, attendu 2461697675", got)
	}
}
