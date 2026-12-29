package main

import (
	"bytes"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/skarm/dispo"
)

type dispositionCase struct {
	ID          string
	Name        string
	Kind        string
	Expected    string
	Header      string
	ContentType string
	body        []byte
}

type app struct {
	index []byte
	byID  map[string]dispositionCase
}

var pageTemplate = template.Must(template.New("index").Parse(indexHTML))

const maxDemoConnections = 64

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "HTTP listen address")
	shouldOpen := flag.Bool("open", true, "open the demo page in the default browser")
	flag.Parse()

	server := newDemoServer(newApp(defaultCases()))

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}

	pageURL := demoURL(listener.Addr())
	log.Printf("Content-Disposition demo: %s", pageURL)

	if *shouldOpen {
		if err := openBrowser(pageURL); err != nil {
			log.Printf("open browser: %v", err)
		}
	}

	if err := server.Serve(limitConnections(listener, maxDemoConnections)); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func demoURL(addr net.Addr) string {
	// Wildcards select listening interfaces. Give the local browser a destination.
	if tcp, ok := addr.(*net.TCPAddr); ok && tcp.IP.IsUnspecified() {
		ip := net.IPv6loopback
		if tcp.IP.To4() != nil {
			ip = net.IPv4(127, 0, 0, 1)
		}

		addr = &net.TCPAddr{IP: ip, Port: tcp.Port}
	}

	return (&url.URL{Scheme: "http", Host: addr.String()}).String()
}

func newDemoServer(a *app) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.handleIndex)
	mux.HandleFunc("GET /download/{id}", a.handleDownload)

	return &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
}

type limitedListener struct {
	net.Listener
	slots     chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

func limitConnections(listener net.Listener, limit int) net.Listener {
	return &limitedListener{
		Listener: listener,
		slots:    make(chan struct{}, limit),
		done:     make(chan struct{}),
	}
}

func (l *limitedListener) Accept() (net.Conn, error) {
	// Reserve a slot before accepting so waiting clients stay in the TCP backlog.
	select {
	case <-l.done:
		return nil, net.ErrClosed
	case l.slots <- struct{}{}:
	}

	conn, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}

	return &limitedConn{Conn: conn, slots: l.slots}, nil
}

func (l *limitedListener) Close() error {
	l.closeOnce.Do(func() { close(l.done) })
	return l.Listener.Close()
}

type limitedConn struct {
	net.Conn
	slots       chan struct{}
	releaseOnce sync.Once
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.releaseOnce.Do(func() { <-c.slots })
	return err
}

func openBrowser(url string) error {
	var cmd *exec.Cmd

	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}

	return startBrowser(cmd)
}

func startBrowser(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}

	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("browser process: %v", err)
		}
	}()

	return nil
}

func newApp(cases []dispositionCase) *app {
	// Case data is fixed for the lifetime of the demo. Keep the escaped page
	// alongside the lookup map instead of rendering it on every request.
	var index bytes.Buffer
	if err := pageTemplate.Execute(&index, cases); err != nil {
		panic(fmt.Sprintf("render index: %v", err))
	}

	byID := make(map[string]dispositionCase, len(cases))
	for _, c := range cases {
		c.body = fmt.Appendf(nil, "case: %s\nexpected: %s\n\nContent-Disposition:\n%s\n", c.Name, c.Expected, c.Header)
		byID[c.ID] = c
	}

	return &app{
		index: index.Bytes(),
		byID:  byID,
	}
}

func defaultCases() []dispositionCase {
	return []dispositionCase{
		{
			ID:          "dispo-unicode-backslash",
			Name:        "dispo.Attachment",
			Kind:        "valid",
			Expected:    `ТЕСТ ФАЙЛ_ДОК_2023-04-04_17-46-52.txt`,
			Header:      dispo.Attachment(`ТЕСТ ФАЙЛ\ДОК_2023-04-04_17-46-52.txt`),
			ContentType: "text/plain; charset=utf-8",
		},
		{
			ID:          "dispo-emoji",
			Name:        "dispo.Attachment + emoji",
			Kind:        "valid",
			Expected:    "invoice-🔥-2026.txt",
			Header:      dispo.Attachment("invoice-🔥-2026.txt"),
			ContentType: "text/plain; charset=utf-8",
		},
		{
			ID:          "dispo-inline",
			Name:        "dispo.Inline",
			Kind:        "valid",
			Expected:    "пример-inline.txt",
			Header:      dispo.Inline("пример-inline.txt"),
			ContentType: "text/plain; charset=utf-8",
		},
		{
			ID:          "filename-only",
			Name:        "filename only",
			Kind:        "fallback",
			Expected:    "fallback-report.txt",
			Header:      `attachment; filename="fallback-report.txt"`,
			ContentType: "text/plain; charset=utf-8",
		},
		{
			ID:          "filename-star-only",
			Name:        "filename* only",
			Kind:        "valid",
			Expected:    "отчет-utf8-only.txt",
			Header:      `attachment; filename*=UTF-8''%D0%BE%D1%82%D1%87%D0%B5%D1%82-utf8-only.txt`,
			ContentType: "text/plain; charset=utf-8",
		},
		{
			ID:          "filename-and-star",
			Name:        "filename + filename*",
			Kind:        "valid",
			Expected:    "отчет-valid-star.txt",
			Header:      `attachment; filename="fallback.txt"; filename*=UTF-8''%D0%BE%D1%82%D1%87%D0%B5%D1%82-valid-star.txt`,
			ContentType: "text/plain; charset=utf-8",
		},
		{
			ID:          "invalid-raw-utf8",
			Name:        "raw UTF-8 in filename*",
			Kind:        "invalid",
			Expected:    "browser-dependent",
			Header:      `attachment; filename="fallback.txt"; filename*=UTF-8''сырой utf8.txt`,
			ContentType: "text/plain; charset=utf-8",
		},
		{
			ID:          "encoded-backslash",
			Name:        "encoded backslash in filename*",
			Kind:        "edge",
			Expected:    `browser-dependent: тест\doc.txt or sanitized`,
			Header:      `attachment; filename="fallback.txt"; filename*=UTF-8''%D1%82%D0%B5%D1%81%D1%82%5Cdoc.txt`,
			ContentType: "text/plain; charset=utf-8",
		},
	}
}

func (a *app) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := w.Write(a.index); err != nil {
		log.Printf("write index: %v", err)
	}
}

func (a *app) handleDownload(w http.ResponseWriter, r *http.Request) {
	c, ok := a.byID[r.PathValue("id")]
	if !ok {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", c.ContentType)
	w.Header().Set("Content-Disposition", c.Header)
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if _, err := w.Write(c.body); err != nil {
		log.Printf("write download: %v", err)
	}
}

const indexHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Content-Disposition Lab</title>
  <style>
    :root {
      color-scheme: light dark;
      --bg: #f7f8fb;
      --fg: #151923;
      --muted: #5d6678;
      --line: #d8deea;
      --panel: #ffffff;
      --code: #f1f4f9;
      --accent: #0f6b5f;
      --accent-contrast: #ffffff;
      --warn: #8a4d00;
      --bad: #9f2f2f;
      font-family: Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
      line-height: 1.45;
    }
    @media (prefers-color-scheme: dark) {
      :root {
        --bg: #111318;
        --fg: #edf1f7;
        --muted: #a9b1c2;
        --line: #2b3240;
        --panel: #191d25;
        --code: #10141b;
        --accent: #31b3a3;
        --accent-contrast: #071311;
        --warn: #d7a84d;
        --bad: #ff8d8d;
      }
    }
    * {
      box-sizing: border-box;
    }
    body {
      margin: 0;
      background: var(--bg);
      color: var(--fg);
    }
    main {
      max-width: 1240px;
      margin: 0 auto;
      padding: 28px 18px 44px;
    }
    header {
      display: flex;
      align-items: end;
      justify-content: space-between;
      gap: 16px;
      margin-bottom: 18px;
    }
    h1 {
      margin: 0;
      font-size: 26px;
      line-height: 1.15;
      letter-spacing: 0;
    }
    .subhead {
      margin: 6px 0 0;
      color: var(--muted);
      font-size: 14px;
    }
    .endpoint {
      color: var(--muted);
      font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
      font-size: 13px;
      white-space: nowrap;
    }
    table {
      width: 100%;
      border-collapse: separate;
      border-spacing: 0;
      overflow: hidden;
      background: var(--panel);
      border: 1px solid var(--line);
      border-radius: 8px;
    }
    th,
    td {
      padding: 13px 14px;
      border-bottom: 1px solid var(--line);
      text-align: left;
      vertical-align: top;
    }
    th {
      color: var(--muted);
      font-size: 12px;
      font-weight: 700;
      letter-spacing: 0;
      text-transform: uppercase;
    }
    tr:last-child td {
      border-bottom: 0;
    }
    .case {
      min-width: 210px;
    }
    .case-name {
      display: block;
      margin-bottom: 7px;
      font-weight: 700;
    }
    .pill {
      display: inline-flex;
      align-items: center;
      min-height: 24px;
      padding: 2px 8px;
      border-radius: 999px;
      border: 1px solid var(--line);
      font-size: 12px;
      line-height: 18px;
      color: var(--muted);
    }
    .pill.valid {
      color: var(--accent);
      border-color: color-mix(in srgb, var(--accent) 44%, var(--line));
    }
    .pill.invalid {
      color: var(--bad);
      border-color: color-mix(in srgb, var(--bad) 44%, var(--line));
    }
    .pill.edge,
    .pill.fallback {
      color: var(--warn);
      border-color: color-mix(in srgb, var(--warn) 42%, var(--line));
    }
    code {
      display: block;
      max-width: 100%;
      padding: 10px 11px;
      overflow-wrap: anywhere;
      border-radius: 6px;
      background: var(--code);
      font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
      font-size: 12.5px;
      line-height: 1.45;
    }
    .expected {
      min-width: 180px;
      color: var(--muted);
      overflow-wrap: anywhere;
    }
    .actions {
      width: 176px;
      white-space: nowrap;
    }
    .button {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      min-width: 74px;
      min-height: 34px;
      margin: 0 6px 6px 0;
      padding: 6px 10px;
      border: 1px solid var(--line);
      border-radius: 6px;
      background: var(--panel);
      color: var(--fg);
      font: inherit;
      font-size: 13px;
      font-weight: 700;
      text-decoration: none;
      cursor: pointer;
    }
    .button.primary {
      border-color: var(--accent);
      background: var(--accent);
      color: var(--accent-contrast);
    }
    .button:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
    }
    @media (max-width: 860px) {
      header {
        display: block;
      }
      .endpoint {
        margin-top: 10px;
        white-space: normal;
      }
      table,
      tbody,
      tr,
      td {
        display: block;
      }
      thead {
        display: none;
      }
      tr {
        border-bottom: 1px solid var(--line);
      }
      tr:last-child {
        border-bottom: 0;
      }
      td {
        border-bottom: 0;
        padding: 10px 12px;
      }
      td::before {
        content: attr(data-label);
        display: block;
        margin-bottom: 5px;
        color: var(--muted);
        font-size: 12px;
        font-weight: 700;
        text-transform: uppercase;
      }
      .actions {
        width: auto;
      }
    }
  </style>
</head>
<body>
  <main>
    <header>
      <div>
        <h1>Content-Disposition Lab</h1>
        <p class="subhead">Compare browser filenames for valid and intentionally broken header variants.</p>
      </div>
      <div class="endpoint">GET /download/{case}</div>
    </header>

    <table>
      <thead>
        <tr>
          <th>Case</th>
          <th>Expected filename</th>
          <th>Response header</th>
          <th>Actions</th>
        </tr>
      </thead>
      <tbody>
        {{range .}}
        <tr>
          <td class="case" data-label="Case">
            <span class="case-name">{{.Name}}</span>
            <span class="pill {{.Kind}}">{{.Kind}}</span>
          </td>
          <td class="expected" data-label="Expected filename">{{.Expected}}</td>
          <td data-label="Response header"><code>{{.Header}}</code></td>
          <td class="actions" data-label="Actions">
            <a class="button primary" href="/download/{{.ID}}">Download</a>
            <button class="button" type="button" data-copy="{{.Header}}">Copy</button>
          </td>
        </tr>
        {{end}}
      </tbody>
    </table>
  </main>

  <script>
    document.querySelectorAll("[data-copy]").forEach((button) => {
      const original = button.textContent;
      button.addEventListener("click", async () => {
        try {
          await navigator.clipboard.writeText(button.dataset.copy);
          button.textContent = "Copied";
        } catch {
          button.textContent = "Failed";
        }
        setTimeout(() => {
          button.textContent = original;
        }, 1000);
      });
    });
  </script>
</body>
</html>
`
