package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"RoadmapKV/src/clientserver"
	"RoadmapKV/src/storage"
)

const maxSamples = 1_000_000

type result struct {
	latency time.Duration
	err     error
}

type summary struct {
	count  int64
	errors int64
	samples []time.Duration
}

func (s *summary) add(r result, random *rand.Rand) {
	if r.err != nil {
		s.errors++
		return
	}

	s.count++
	if len(s.samples) < maxSamples {
		s.samples = append(s.samples, r.latency)
		return
	}

	// Reservoir sampling keeps percentile calculations bounded for long runs.
	index := random.Int63n(s.count)
	if index < maxSamples {
		s.samples[index] = r.latency
	}
}

func percentile(samples []time.Duration, fraction float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	index := int(float64(len(samples)-1) * fraction)
	return samples[index]
}

func main() {
	duration := flag.Duration("duration", 10*time.Second, "duration of each concurrency test")
	command := flag.String("command", "PING", "newline-delimited command to benchmark")
	clientList := flag.String("clients", "1,8,32,64", "comma-separated concurrent client counts")
	flag.Parse()

	clients, err := parseClients(*clientList)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *duration <= 0 {
		fmt.Fprintln(os.Stderr, "-duration must be positive")
		os.Exit(2)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, "listen:", err)
		os.Exit(1)
	}
	defer listener.Close()

	serverDone := make(chan error, 1)
	go func() {
		serverDone <- clientserver.Serve(listener, storage.NewStore())
	}()

	fmt.Printf("RoadmapKV benchmark: command=%q duration=%s GOMAXPROCS=%d\n", *command, *duration, runtime.GOMAXPROCS(0))
	fmt.Println("clients\tops/sec\terrors\tp50\tp95\tp99\tmax")
	for _, clientCount := range clients {
		stats, elapsed, err := runLevel(listener.Addr().String(), strings.TrimRight(*command, "\r\n"), clientCount, *duration)
		if err != nil {
			fmt.Fprintln(os.Stderr, "benchmark:", err)
			_ = listener.Close()
			<-serverDone
			os.Exit(1)
		}
		if len(stats.samples) > 1 {
			sort.Slice(stats.samples, func(i, j int) bool { return stats.samples[i] < stats.samples[j] })
		}
		fmt.Printf("%d\t%.0f\t%d\t%s\t%s\t%s\t%s\n",
			clientCount,
			float64(stats.count)/elapsed.Seconds(),
			stats.errors,
			percentile(stats.samples, .50),
			percentile(stats.samples, .95),
			percentile(stats.samples, .99),
			percentile(stats.samples, 1),
		)
	}

	_ = listener.Close()
	if err := <-serverDone; err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
		os.Exit(1)
	}
}

func parseClients(value string) ([]int, error) {
	var clients []int
	for _, item := range strings.Split(value, ",") {
		clientCount, err := strconv.Atoi(strings.TrimSpace(item))
		if err != nil || clientCount <= 0 {
			return nil, fmt.Errorf("invalid client count %q", item)
		}
		clients = append(clients, clientCount)
	}
	if len(clients) == 0 {
		return nil, fmt.Errorf("at least one client count is required")
	}
	return clients, nil
}

func runLevel(address, command string, clientCount int, duration time.Duration) (summary, time.Duration, error) {
	conns := make([]net.Conn, clientCount)
	readers := make([]*bufio.Reader, clientCount)
	for i := range conns {
		conn, err := net.Dial("tcp", address)
		if err != nil {
			for _, opened := range conns[:i] {
				_ = opened.Close()
			}
			return summary{}, 0, fmt.Errorf("connect client %d: %w", i, err)
		}
		conns[i] = conn
		readers[i] = bufio.NewReader(conn)
	}

	results := make(chan result, clientCount*2)
	start := make(chan struct{})
	var deadline time.Time
	var workers sync.WaitGroup
	for i := range conns {
		workers.Add(1)
		go func(conn net.Conn, reader *bufio.Reader) {
			defer workers.Done()
			<-start
			for {
				if time.Now().After(deadline) {
					return
				}

				begin := time.Now()
				if _, err := io.WriteString(conn, command+"\n"); err != nil {
					results <- result{err: err}
					return
				}
				if _, err := reader.ReadString('\n'); err != nil {
					results <- result{err: err}
					return
				}
				results <- result{latency: time.Since(begin)}
			}
		}(conns[i], readers[i])
	}

	var stats summary
	collectorDone := make(chan struct{})
	go func() {
		random := rand.New(rand.NewSource(1))
		for result := range results {
			stats.add(result, random)
		}
		close(collectorDone)
	}()
	started := time.Now()
	deadline = started.Add(duration)
	close(start)
	workers.Wait()
	elapsed := time.Since(started)
	for _, conn := range conns {
		_ = conn.Close()
	}
	close(results)
	<-collectorDone
	return stats, elapsed, nil
}
