package httpx

import (
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestListenBusyPortLeavesOtherProgramRunning(t *testing.T) {
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("other")) })}
	go srv.Serve(other) //nolint:errcheck // closed at the end of the test
	defer srv.Close()

	ln, err := Listen(other.Addr().String())
	if err == nil {
		ln.Close()
		t.Fatal("Listen on a busy port succeeded")
	}
	for _, want := range []string{"already used by another program", "left running", "HTTP_ADDR"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message %q does not contain %q", err, want)
		}
	}

	resp, err := http.Get("http://" + other.Addr().String())
	if err != nil {
		t.Fatalf("the other program stopped answering: %v", err)
	}
	resp.Body.Close()
}

func TestListenFreePort(t *testing.T) {
	ln, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
}
