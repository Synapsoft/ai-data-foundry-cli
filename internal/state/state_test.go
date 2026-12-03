package state

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

const perWriter = 40

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestRecordLookupOverwrite(t *testing.T) {
	s := open(t, t.TempDir())
	ctx := context.Background()
	if _, ok, err := s.Lookup(ctx, "h", "P1"); ok || err != nil {
		t.Fatalf("lookup in empty store: ok=%v err=%v", ok, err)
	}
	if err := s.Record(ctx, "h", "P1", "u1", "submitted"); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, "h", "P1", "u2", "succeeded"); err != nil {
		t.Fatal(err)
	}
	e, ok, err := s.Lookup(ctx, "h", "P1")
	if err != nil || !ok || e.DocumentUUID != "u2" || e.Outcome != "succeeded" || e.UpdatedAt.IsZero() {
		t.Fatalf("Lookup = %+v ok=%v err=%v", e, ok, err)
	}
	if _, ok, _ := s.Lookup(ctx, "h", "P2"); ok {
		t.Errorf("the same hash in another project must be separate")
	}
}

// writeMany writes perWriter keys unique to each writer name, plus one shared key everyone contends for.
func writeMany(s *Store, writer string) error {
	ctx := context.Background()
	for i := range perWriter {
		if err := s.Record(ctx, fmt.Sprintf("%s-%d", writer, i), "P", "uuid-"+writer, "submitted"); err != nil {
			return err
		}
		if err := s.Record(ctx, "shared", "P", "uuid-"+writer, strconv.Itoa(i)); err != nil {
			return err
		}
	}
	return nil
}

// TestHelperProcessWriter runs only as a separate process (spawned by TestConcurrentProcessesAndGoroutines).
func TestHelperProcessWriter(t *testing.T) {
	dir := os.Getenv("AIDF_STATE_TEST_DIR")
	if dir == "" {
		t.Skip("helper process only")
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := writeMany(s, os.Getenv("AIDF_STATE_TEST_WRITER")); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentProcessesAndGoroutines(t *testing.T) {
	dir := t.TempDir()
	procs := []string{"proc-a", "proc-b", "proc-c"}
	goroutines := []string{"go-a", "go-b", "go-c", "go-d"}

	var wg sync.WaitGroup
	errs := make(chan error, len(procs)+len(goroutines))
	for _, name := range procs {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcessWriter$", "-test.count=1")
		cmd.Env = append(os.Environ(), "AIDF_STATE_TEST_DIR="+dir, "AIDF_STATE_TEST_WRITER="+name)
		wg.Go(func() {
			if out, err := cmd.CombinedOutput(); err != nil {
				errs <- fmt.Errorf("%s: %v\n%s", name, err, out)
			}
		})
	}
	// Split into two store instances even within one process so writes from different connection pools collide.
	stores := []*Store{open(t, dir), open(t, dir)}
	for i, name := range goroutines {
		s := stores[i%2]
		wg.Go(func() {
			if err := writeMany(s, name); err != nil {
				errs <- fmt.Errorf("%s: %w", name, err)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	s := open(t, dir)
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM documents WHERE sha256 != 'shared'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if want := (len(procs) + len(goroutines)) * perWriter; n != want {
		t.Errorf("row count = %d, want %d (lost writes)", n, want)
	}
	var check string
	if err := s.db.QueryRow(`PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		t.Errorf("integrity_check = %q (%v)", check, err)
	}
	if _, ok, err := s.Lookup(context.Background(), "shared", "P"); !ok || err != nil {
		t.Errorf("cannot read the shared key: ok=%v err=%v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Errorf("DB file location: %v", err)
	}
}

func TestHashFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(p, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := HashFile(p)
	if err != nil || h != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("HashFile = %q, %v", h, err)
	}
}
