package main

import (
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestIndexAndDownloads(t *testing.T) {
	cases := defaultCases()
	a := newApp(cases)
	index := httptest.NewRecorder()
	a.handleIndex(index, httptest.NewRequest(http.MethodGet, "/", nil))
	if index.Code != http.StatusOK || index.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("unexpected index response: %d %v", index.Code, index.Header())
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			if !strings.Contains(index.Body.String(), `href="/download/`+c.ID+`"`) {
				t.Fatalf("index missing download link for %q", c.ID)
			}
			request := httptest.NewRequest(http.MethodGet, "/download/"+c.ID, nil)
			request.SetPathValue("id", c.ID)
			response := httptest.NewRecorder()
			a.handleDownload(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("download status: %d", response.Code)
			}
			for key, want := range map[string]string{
				"Content-Type": c.ContentType, "Content-Disposition": c.Header, "X-Content-Type-Options": "nosniff",
			} {
				if got := response.Header().Get(key); got != want {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}
			if !strings.Contains(response.Body.String(), c.Header) {
				t.Fatal("download body missing the header being demonstrated")
			}
			wantBody := "case: " + c.Name + "\nexpected: " + c.Expected + "\n\nContent-Disposition:\n" + c.Header + "\n"
			if response.Body.String() != wantBody {
				t.Fatalf("download body = %q, want %q", response.Body.String(), wantBody)
			}
		})
	}
	missing := httptest.NewRecorder()
	a.handleDownload(missing, httptest.NewRequest(http.MethodGet, "/download/missing", nil))
	if missing.Code != http.StatusNotFound || missing.Header().Get("Content-Disposition") != "" {
		t.Fatalf("unexpected missing download response: %d %v", missing.Code, missing.Header())
	}
}

func TestDemoServerReadDeadlines(t *testing.T) {
	server := newDemoServer(newApp(defaultCases()))
	if server.ReadTimeout <= 0 {
		t.Error("the server must set a finite request read deadline")
	}
	if server.IdleTimeout <= 0 {
		t.Error("the server must set a finite keep-alive idle deadline")
	}
}

type testListener struct {
	accept func() (net.Conn, error)
}

func (l testListener) Accept() (net.Conn, error) { return l.accept() }
func (testListener) Close() error                { return nil }
func (testListener) Addr() net.Addr              { return nil }

func TestLimitedListenerConnectionLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		listener := limitConnections(testListener{accept: func() (net.Conn, error) {
			conn, peer := net.Pipe()
			peer.Close()
			return conn, nil
		}}, 1)
		defer listener.Close()

		type acceptResult struct {
			conn net.Conn
			err  error
		}
		accept := func() <-chan acceptResult {
			result := make(chan acceptResult, 1)
			go func() {
				conn, err := listener.Accept()
				result <- acceptResult{conn, err}
			}()
			return result
		}

		first, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer first.Close()
		pending := accept()
		synctest.Wait()
		if len(pending) != 0 {
			t.Fatal("Accept completed while the only connection slot was occupied")
		}
		if err := first.Close(); err != nil {
			t.Fatal(err)
		}

		synctest.Wait()
		var second net.Conn
		select {
		case result := <-pending:
			if result.err != nil {
				t.Fatal(result.err)
			}
			second = result.conn
		default:
			t.Fatal("closing the first connection did not free its slot")
		}
		defer second.Close()

		first.Close()
		pending = accept()
		synctest.Wait()
		if len(pending) != 0 {
			t.Fatal("closing the first connection twice freed an extra slot")
		}
		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		select {
		case result := <-pending:
			if !errors.Is(result.err, net.ErrClosed) {
				t.Fatalf("Accept error after listener close = %v, want net.ErrClosed", result.err)
			}
		default:
			t.Fatal("closing the listener did not unblock Accept")
		}
	})
}

func TestLimitedListenerReleasesSlotOnAcceptError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		acceptErr := errors.New("test accept error")
		listener := limitConnections(testListener{accept: func() (net.Conn, error) {
			return nil, acceptErr
		}}, 1)
		defer listener.Close()

		for range 2 {
			if _, err := listener.Accept(); !errors.Is(err, acceptErr) {
				t.Fatalf("Accept error = %v, want %v", err, acceptErr)
			}
		}
	})
}

func TestIndexEscapesCaseData(t *testing.T) {
	payload := `<script>alert("case")</script>`
	a := newApp([]dispositionCase{{ID: "example", Name: payload, Header: payload, Expected: payload}})
	response := httptest.NewRecorder()
	a.handleIndex(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(response.Body.String(), payload) || !strings.Contains(response.Body.String(), "&lt;script&gt;") {
		t.Fatal("case data was not HTML-escaped")
	}
}

func TestIndexConcurrentRequests(t *testing.T) {
	a := newApp(defaultCases())
	first := httptest.NewRecorder()
	a.handleIndex(first, httptest.NewRequest(http.MethodGet, "/", nil))
	want := first.Body.String()
	var workers sync.WaitGroup
	workers.Add(16)
	for range 16 {
		go func() {
			defer workers.Done()
			for range 20 {
				response := httptest.NewRecorder()
				a.handleIndex(response, httptest.NewRequest(http.MethodGet, "/", nil))
				if response.Code != http.StatusOK || response.Body.String() != want {
					t.Error("concurrent index response changed")
				}
			}
		}()
	}
	workers.Wait()
}

type browserLogWriter chan string

func (w browserLogWriter) Write(p []byte) (int, error) {
	w <- string(p)
	return len(p), nil
}

func TestStartBrowserReapsProcess(t *testing.T) {
	output := make(browserLogWriter, 1)
	previous := log.Writer()
	log.SetOutput(output)
	t.Cleanup(func() { log.SetOutput(previous) })

	cmd := exec.Command(os.Args[0], "-test.run=^TestBrowserProcess$")
	cmd.Env = append(os.Environ(), "DISPO_BROWSER_HELPER=1")
	if err := startBrowser(cmd); err != nil {
		t.Fatalf("start browser helper: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	select {
	case message := <-output:
		if !strings.Contains(message, "browser") || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 7 {
			t.Fatalf("process was not reaped with its exit status: %q", message)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("browser process exit was not collected or reported")
	}
}

func TestStartBrowserReportsStartFailure(t *testing.T) {
	cmd := exec.Command(t.TempDir() + "/missing-browser")
	if err := startBrowser(cmd); err == nil {
		t.Fatal("missing browser executable should fail to start")
	}
}

func TestBrowserProcess(t *testing.T) {
	if os.Getenv("DISPO_BROWSER_HELPER") == "1" {
		os.Exit(7)
	}
}

type benchmarkResponseWriter struct{ headers http.Header }

func (w benchmarkResponseWriter) Header() http.Header { return w.headers }
func (benchmarkResponseWriter) WriteHeader(int)       {}
func (benchmarkResponseWriter) Write(p []byte) (int, error) {
	return len(p), nil
}

func BenchmarkHandlers(b *testing.B) {
	a := newApp(defaultCases())
	for _, endpoint := range []struct {
		name    string
		path    string
		handler http.HandlerFunc
	}{
		{"Index", "/", a.handleIndex},
		{"Download", "/download/dispo-emoji", a.handleDownload},
	} {
		b.Run(endpoint.name, func(b *testing.B) {
			request := httptest.NewRequest(http.MethodGet, endpoint.path, nil)
			request.SetPathValue("id", "dispo-emoji")
			writer := benchmarkResponseWriter{headers: make(http.Header)}
			b.ReportAllocs()
			for b.Loop() {
				endpoint.handler(writer, request)
			}
		})
	}
}

func TestDownloadConcurrentRequests(t *testing.T) {
	a := newApp(defaultCases())
	var workers sync.WaitGroup
	for _, c := range defaultCases() {
		for range 4 {
			workers.Go(func() {
				for range 20 {
					request := httptest.NewRequest(http.MethodGet, "/download/"+c.ID, nil)
					request.SetPathValue("id", c.ID)
					response := httptest.NewRecorder()
					a.handleDownload(response, request)
					want := "case: " + c.Name + "\nexpected: " + c.Expected + "\n\nContent-Disposition:\n" + c.Header + "\n"
					if response.Code != http.StatusOK || response.Body.String() != want {
						t.Error("concurrent download response changed")
					}
				}
			})
		}
	}
	workers.Wait()
}
