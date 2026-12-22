package savesync

import (
	"fmt"
	"sync"
	"testing"
)

// Écritures simultanées de sync.json (agent, icône, ligne de commande) : aucune n'efface l'autre (TASK-047).
func TestConfigConcurrentUpdates(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const n = 20
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			if _, err := UpdateConfig(func(c Config) (Config, error) {
				return AddPeer(c, Peer{Name: fmt.Sprint("m", i), URL: fmt.Sprint("https://m", i, ":1"), Fingerprint: fmt.Sprint(i)}), nil
			}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := len(LoadConfig().Peers); got != n {
		t.Errorf("%d machines gardées, attendu %d", got, n)
	}
}
