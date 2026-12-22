package agent

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// logTo : la sortie d'erreur va dans path, ouvert en ajout comme par startDetached.
func logTo(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = f
	t.Cleanup(func() { os.Stderr = old; f.Close() })
}

// Une ligne par requête : date, et raison d'un refus ; ni jeton, ni paramètres, ni ligne en plus.
func TestLogLineDateAndReason(t *testing.T) {
	s, _, _ := agentFixture(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s.logOn = true
	h := s.httpServer().Handler
	logTo(t, agentLogPath())
	do(h, "GET", "/v1/info", "secret-token", "")
	do(h, "GET", "/v1/info?x=param", "mauvais-jeton", "")
	do(h, "GET", "/v1/inconnu%0Afausse", "secret-token", "")
	data, err := os.ReadFile(agentLogPath())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	want := []string{
		`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d GET /v1/info 200 \d+ms$`,
		`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d GET /v1/info 401 \d+ms : jeton refusé$`,
		`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d GET /v1/inconnu fausse 404 \d+ms$`,
	}
	if len(lines) != len(want) {
		t.Fatalf("%d lignes, attendu %d :\n%s", len(lines), len(want), data)
	}
	for i, re := range want {
		if !regexp.MustCompile(re).MatchString(lines[i]) {
			t.Errorf("ligne %q, attendu %s", lines[i], re)
		}
	}
}

// L'agent met de côté son propre journal ; une autre sortie d'erreur n'y touche pas.
func TestRotateOwnLog(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := agentLogPath()
	logTo(t, filepath.Join(t.TempDir(), "terminal"))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("ancien journal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Stderr.WriteString("sortie plus longue que la limite\n")
	rotateOwnLog(4)
	if _, err := os.Stat(path + ".old"); !os.IsNotExist(err) {
		t.Errorf("journal mis de côté alors que l'agent écrit ailleurs (%v)", err)
	}
	logTo(t, path)
	rotateOwnLog(4)
	os.Stderr.WriteString("suite\n")
	log, _ := os.ReadFile(path)
	old, _ := os.ReadFile(path + ".old")
	if string(log) != "suite\n" || string(old) != "ancien journal\n" {
		t.Errorf("journal %q, .old %q", log, old)
	}
}

// slowReader : pause au milieu du corps.
type slowReader struct {
	parts []string
	pause time.Duration
}

func (r *slowReader) Read(p []byte) (int, error) {
	if len(r.parts) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.parts[0])
	r.parts = r.parts[1:]
	if len(r.parts) == 0 {
		time.Sleep(r.pause)
	}
	return n, nil
}

// Trace active (l'agent lancé en arrière-plan), une route qui allonge son délai de lecture reçoit un
// corps plus lent que le ReadTimeout : la trace ne cache pas la connexion.
func TestLoggedKeepsReadDeadline(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	logTo(t, filepath.Join(t.TempDir(), "log"))
	var got string
	var readErr, deadlineErr error
	h := (&service{}).logged(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadlineErr = http.NewResponseController(w).SetReadDeadline(time.Now().Add(20 * time.Second))
		data, err := io.ReadAll(r.Body)
		got, readErr = string(data), err
	}))
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ReadTimeout = 200 * time.Millisecond
	srv.Start()
	defer srv.Close()
	resp, err := http.Post(srv.URL, "", &slowReader{parts: []string{"début ", "fin"}, pause: 500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if deadlineErr != nil || readErr != nil || got != "début fin" {
		t.Errorf("corps %q, lecture %v, délai %v", got, readErr, deadlineErr)
	}
}
