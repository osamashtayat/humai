// Command wsprobe is the M0 WebSocket capacity spike (docs/plan.md §0.1, §5.1). The server holds connections the way
// the real one will (coder/websocket, a read pump and a write pump per connection, 25 s pings, 1 KB read limit) and
// reports memory; the client opens N connections at a set rate and optionally sends chat-sized messages, measuring
// echo round trips.
//
//	go run ./cmd/wsprobe server -addr 127.0.0.1:9000
//	go run ./cmd/wsprobe client -n 12000 -rate 600 -msg-every 10s -hold 60s
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: wsprobe server|client [flags]")
	}
	switch os.Args[1] {
	case "server":
		server(os.Args[2:])
	case "client":
		client(os.Args[2:])
	default:
		log.Fatalf("unknown mode %q", os.Args[1])
	}
}

// ---------------- server ----------------

type Stats struct {
	Conns       int64  `json:"conns"`
	Goroutines  int    `json:"goroutines"`
	HeapInuse   uint64 `json:"heapInuse"`
	StackInuse  uint64 `json:"stackInuse"`
	Sys         uint64 `json:"sys"`
	MaxRSSBytes int64  `json:"maxRssBytes"`
	Echoes      int64  `json:"echoes"`
}

func server(args []string) {
	fs := flag.NewFlagSet("server", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:9000", "listen address")
	_ = fs.Parse(args)

	var conns, echoes atomic.Int64
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c.SetReadLimit(1024)
		conns.Add(1)
		defer conns.Add(-1)
		connCtx, cancel := context.WithCancel(ctx)
		defer cancel()

		send := make(chan []byte, 64)
		go writePump(connCtx, cancel, c, send) // write pump: the only writer
		for {                                  // read pump
			_, data, err := c.Read(connCtx)
			if err != nil {
				c.CloseNow()
				return
			}
			echoes.Add(1)
			select {
			case send <- data:
			default: // slow consumer: drop the connection, never block the reader
				c.Close(websocket.StatusPolicyViolation, "slow consumer")
				return
			}
		}
	})
	mux.HandleFunc("/stats", func(w http.ResponseWriter, _ *http.Request) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		var ru syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
		rss := ru.Maxrss // bytes on darwin, KB on linux
		if runtime.GOOS == "linux" {
			rss *= 1024
		}
		_ = json.NewEncoder(w).Encode(Stats{Conns: conns.Load(), Goroutines: runtime.NumGoroutine(),
			HeapInuse: m.HeapInuse, StackInuse: m.StackInuse, Sys: m.Sys, MaxRSSBytes: rss, Echoes: echoes.Load()})
	})

	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
	log.Printf("wsprobe server on %s (GOMAXPROCS=%d)", *addr, runtime.GOMAXPROCS(0))
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func writePump(ctx context.Context, cancel context.CancelFunc, c *websocket.Conn, send <-chan []byte) {
	defer cancel()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-send:
			wctx, done := context.WithTimeout(ctx, 5*time.Second)
			err := c.Write(wctx, websocket.MessageText, msg)
			done()
			if err != nil {
				return
			}
		case <-ping.C:
			pctx, done := context.WithTimeout(ctx, 10*time.Second)
			err := c.Ping(pctx)
			done()
			if err != nil {
				return
			}
		}
	}
}

// ---------------- client ----------------

func client(args []string) {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	url := fs.String("url", "ws://127.0.0.1:9000/ws", "server WebSocket URL")
	statsURL := fs.String("stats", "http://127.0.0.1:9000/stats", "server stats URL")
	n := fs.Int("n", 1000, "connections to open")
	rate := fs.Int("rate", 500, "new connections per second")
	every := fs.Duration("msg-every", 0, "each connection sends a 200-byte message this often (0 = idle)")
	hold := fs.Duration("hold", 30*time.Second, "how long to hold all connections after the ramp")
	_ = fs.Parse(args)

	before := fetchStats(*statsURL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		mu      sync.Mutex
		dials   []int64
		rtts    []int64
		failed  atomic.Int64
		open    atomic.Int64
		wg      sync.WaitGroup
		padding = make([]byte, 160)
	)
	for i := range padding {
		padding[i] = 'x'
	}

	start := time.Now()
	tick := time.NewTicker(time.Second / time.Duration(max(1, *rate)))
	for i := 0; i < *n; i++ {
		<-tick.C
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			dctx, done := context.WithTimeout(ctx, 10*time.Second)
			c, _, err := websocket.Dial(dctx, *url, nil)
			done()
			if err != nil {
				if failed.Add(1) <= 3 {
					log.Printf("dial: %v", err)
				}
				return
			}
			mu.Lock()
			dials = append(dials, time.Since(t0).Milliseconds())
			mu.Unlock()
			open.Add(1)
			defer open.Add(-1)
			defer c.CloseNow()

			go func() { // reader: echo round trips
				for {
					_, data, err := c.Read(ctx)
					if err != nil {
						return
					}
					var m struct{ T int64 }
					if json.Unmarshal(data, &m) == nil && m.T > 0 {
						mu.Lock()
						rtts = append(rtts, time.Since(time.Unix(0, m.T)).Microseconds())
						mu.Unlock()
					}
				}
			}()
			if *every <= 0 {
				<-ctx.Done()
				return
			}
			// Random phase so messages don't arrive in lockstep.
			time.Sleep(time.Duration(time.Now().UnixNano() % int64(*every)))
			t := time.NewTicker(*every)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					msg := []byte(`{"T":` + strconv.FormatInt(time.Now().UnixNano(), 10) + `,"p":"` + string(padding) + `"}`)
					if c.Write(ctx, websocket.MessageText, msg) != nil {
						return
					}
				}
			}
		}()
	}
	tick.Stop()
	ramp := time.Since(start)
	log.Printf("ramp done in %s: %d open, %d failed; holding %s", ramp.Round(time.Millisecond), open.Load(), failed.Load(), *hold)
	time.Sleep(*hold)
	during := fetchStats(*statsURL)
	cancel()
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	opened := int64(len(dials))
	fmt.Printf("\n## wsprobe client result\n\n")
	fmt.Printf("- target %d connections at %d/s; opened %d, failed %d; ramp %s; held %s\n", *n, *rate, opened, failed.Load(),
		ramp.Round(time.Millisecond), *hold)
	fmt.Printf("- dial latency ms: p50 %d · p99 %d · max %d\n", pct(dials, 50), pct(dials, 99), pct(dials, 100))
	if *every > 0 {
		fmt.Printf("- echo round trip µs (%d samples, 1 msg / %s / conn): p50 %d · p99 %d · max %d\n", len(rtts), *every,
			pct(rtts, 50), pct(rtts, 99), pct(rtts, 100))
	}
	if before != nil && during != nil && during.Conns > 0 {
		per := func(a, b uint64) uint64 { return (b - min(a, b)) / uint64(during.Conns) }
		fmt.Printf("- server while holding: conns %d · goroutines %d · heap in use %s · stacks %s · Go sys %s · peak RSS %s\n",
			during.Conns, during.Goroutines, mb(during.HeapInuse), mb(during.StackInuse), mb(during.Sys), mb(uint64(during.MaxRSSBytes)))
		fmt.Printf("- per connection: heap+stack %s · Go sys %s · peak RSS %s\n",
			kb(per(before.HeapInuse+before.StackInuse, during.HeapInuse+during.StackInuse)), kb(per(before.Sys, during.Sys)),
			kb(per(uint64(before.MaxRSSBytes), uint64(during.MaxRSSBytes))))
	}
}

func fetchStats(url string) *Stats {
	resp, err := http.Get(url)
	if err != nil {
		log.Printf("stats: %v", err)
		return nil
	}
	defer resp.Body.Close()
	var s Stats
	if json.NewDecoder(resp.Body).Decode(&s) != nil {
		return nil
	}
	return &s
}

func pct(v []int64, p int) int64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	i := (p*len(s) + 99) / 100
	return s[max(0, min(len(s)-1, i-1))]
}

func mb(b uint64) string { return fmt.Sprintf("%.0f MB", float64(b)/(1<<20)) }
func kb(b uint64) string { return fmt.Sprintf("%.1f KB", float64(b)/1024) }
