package remote

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// The data folder was copied to a second machine (rsync of $HOME, a cloned
// VM, a restored home backup): both now write log/<same device>/<seq>.ve.
func TestRegress_SameDeviceIDOnTwoMachines(t *testing.T) {
	fake := NewFakeS3()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cl, _ := NewClient(Creds{Endpoint: srv.URL, Bucket: "b", AccessKey: "k", SecretKey: "s"})
	a := &Syncer{Home: t.TempDir(), Device: "aaaaaaaaaaaaaaaa", C: cl}
	b := &Syncer{Home: t.TempDir(), Device: "aaaaaaaaaaaaaaaa", C: cl}
	ctx := context.Background()
	for _, s := range []*Syncer{a, b} {
		write(t, filepath.Join(s.Home, "keys/daily/group.json"), `{"v":1,"rev":1}`)
		write(t, filepath.Join(s.Home, "log", s.Device, "0000000001.ve"), entryBytes("shared history"))
	}
	if _, err := a.Run(ctx, Both); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Run(ctx, Both); err != nil {
		t.Fatal(err)
	}
	// Each machine now saves something different: both become seq 2.
	write(t, filepath.Join(a.Home, "log", a.Device, "0000000002.ve"), entryBytes("written on machine A"))
	write(t, filepath.Join(b.Home, "log", b.Device, "0000000002.ve"), entryBytes("written on machine B"))
	ra, ea := a.Run(ctx, Both)
	rb, eb := b.Run(ctx, Both)
	t.Logf("A sync: %+v err=%v", ra, ea)
	t.Logf("B sync: %+v err=%v   (sync.json pushed=%d, last_error=%q)", rb, eb, LoadState(b.Home).Pushed, LoadState(b.Home).LastErr)
	got := string(fake.Objects["b/v1/log/aaaaaaaaaaaaaaaa/0000000002.ve"])
	onB, _ := os.ReadFile(filepath.Join(b.Home, "log", b.Device, "0000000002.ve"))
	if got != string(onB) && eb == nil {
		t.Errorf("machine B's entry never reached the bucket, and sync reported success with no warning")
	}
}
