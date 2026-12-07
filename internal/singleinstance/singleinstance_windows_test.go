//go:build windows

package singleinstance

import (
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

var testSeq atomic.Int64

func testName(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("zipscope-test-%d-%d-%d", os.Getpid(), time.Now().UnixNano(), testSeq.Add(1))
}

func TestAcquireFirstInstance(t *testing.T) {
	srv, primary, err := Acquire(testName(t), `C:\comics\book.zip`)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if !primary {
		t.Fatal("first Acquire reported a secondary instance")
	}
	if srv == nil {
		t.Fatal("primary Acquire returned a nil server")
	}
	srv.Close()
}

func TestForwardReachesPrimary(t *testing.T) {
	name := testName(t)
	srv, primary, err := Acquire(name, "")
	if err != nil || !primary {
		t.Fatalf("Acquire primary = %v, %v", primary, err)
	}
	defer srv.Close()

	got := make(chan string, 4)
	srv.Serve(func(p string) { got <- p })

	want := `C:\comics\book.zip`
	if _, primary, err := Acquire(name, want); err != nil {
		t.Fatalf("secondary Acquire: %v", err)
	} else if primary {
		t.Fatal("second Acquire claimed the pipe")
	}

	select {
	case p := <-got:
		if p != want {
			t.Fatalf("forwarded target = %q, want %q", p, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the forwarded target")
	}
}

func TestForwardEmptyTarget(t *testing.T) {
	name := testName(t)
	srv, _, err := Acquire(name, "")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer srv.Close()

	got := make(chan string, 1)
	srv.Serve(func(p string) { got <- p })

	if _, primary, err := Acquire(name, ""); err != nil {
		t.Fatalf("secondary Acquire: %v", err)
	} else if primary {
		t.Fatal("second Acquire claimed the pipe")
	}

	select {
	case p := <-got:
		if p != "" {
			t.Fatalf("forwarded target = %q, want empty", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the empty target")
	}
}

func TestForwardTwice(t *testing.T) {
	name := testName(t)
	srv, _, err := Acquire(name, "")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer srv.Close()

	got := make(chan string, 2)
	srv.Serve(func(p string) { got <- p })

	for _, want := range []string{`C:\one.zip`, `C:\two.zip`} {
		if _, primary, err := Acquire(name, want); err != nil {
			t.Fatalf("Acquire(%q): %v", want, err)
		} else if primary {
			t.Fatalf("Acquire(%q) claimed the pipe", want)
		}
		select {
		case p := <-got:
			if p != want {
				t.Fatalf("forwarded target = %q, want %q", p, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for %q", want)
		}
	}
}
