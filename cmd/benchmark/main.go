package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/marvinlanhenke/go-distributed-cache/internal/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type BenchmarkConfig struct {
	Nodes       []string
	Concurrency int
	Duration    time.Duration
	ValueSize   int
	ReadRatio   float64
}

type BenchmarkResult struct {
	TotalOps  int64
	ReadOps   int64
	WriteOps  int64
	Errors    int64
	Duration  time.Duration
	Latencies []time.Duration
}

func (r *BenchmarkResult) OpsPerSecond() float64 {
	return float64(r.TotalOps) / r.Duration.Seconds()
}

func (r *BenchmarkResult) ErrorRate() float64 {
	if r.TotalOps == 0 {
		return 0
	}
	return float64(r.Errors) / float64(r.TotalOps)
}

func (r *BenchmarkResult) Percentile(p float64) time.Duration {
	if len(r.Latencies) == 0 {
		return 0
	}

	// Sort latencies for percentile calculation
	sorted := make([]time.Duration, len(r.Latencies))
	copy(sorted, r.Latencies)

	// Simple insertion sort for small arrays
	for i := 1; i < len(sorted); i++ {
		key := sorted[i]
		j := i - 1
		for j >= 0 && sorted[j] > key {
			sorted[j+1] = sorted[j]
			j--
		}
		sorted[j+1] = key
	}

	index := int(float64(len(sorted)-1) * p / 100.0)
	return sorted[index]
}

func main() {
	var (
		nodes       = flag.String("nodes", "localhost:8080", "Comma-separated list of cache nodes")
		concurrency = flag.Int("concurrency", 10, "Number of concurrent clients")
		duration    = flag.Duration("duration", 30*time.Second, "Benchmark duration")
		valueSize   = flag.Int("value-size", 1024, "Size of values in bytes")
		readRatio   = flag.Float64("read-ratio", 0.8, "Ratio of read operations (0.0-1.0)")
	)
	flag.Parse()

	config := BenchmarkConfig{
		Nodes:       []string{*nodes},
		Concurrency: *concurrency,
		Duration:    *duration,
		ValueSize:   *valueSize,
		ReadRatio:   *readRatio,
	}

	fmt.Printf("Starting benchmark with config:\n")
	fmt.Printf("  Nodes: %v\n", config.Nodes)
	fmt.Printf("  Concurrency: %d\n", config.Concurrency)
	fmt.Printf("  Duration: %v\n", config.Duration)
	fmt.Printf("  Value Size: %d bytes\n", config.ValueSize)
	fmt.Printf("  Read Ratio: %.2f\n", config.ReadRatio)
	fmt.Printf("\n")

	result := runBenchmark(config)
	printResults(result)
}

func runBenchmark(config BenchmarkConfig) *BenchmarkResult {
	// Create gRPC connections
	var clients []pb.CacheServiceClient
	var conns []*grpc.ClientConn

	for _, node := range config.Nodes {
		conn, err := grpc.NewClient(node, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			log.Fatalf("Failed to connect to %s: %v", node, err)
		}
		conns = append(conns, conn)
		clients = append(clients, pb.NewCacheServiceClient(conn))
	}

	defer func() {
		for _, conn := range conns {
			conn.Close()
		}
	}()

	// Pre-populate some keys
	fmt.Println("Pre-populating cache...")
	value := generateValue(config.ValueSize)
	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("key-%d", i)
		client := clients[i%len(clients)]
		client.Set(context.Background(), &pb.SetRequest{Key: key, Value: value})
	}

	// Benchmark variables
	var (
		totalOps  int64
		readOps   int64
		writeOps  int64
		errors    int64
		latencies []time.Duration
		latencyMu sync.Mutex
	)

	// Start benchmark
	start := time.Now()
	done := make(chan struct{})

	// Stop after duration
	go func() {
		time.Sleep(config.Duration)
		close(done)
	}()

	var wg sync.WaitGroup

	// Start workers
	for i := 0; i < config.Concurrency; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()

			client := clients[workerID%len(clients)]
			rng := rand.New(rand.NewSource(time.Now().UnixNano() + int64(workerID)))

			for {
				select {
				case <-done:
					return
				default:
					opStart := time.Now()
					var err error

					if rng.Float64() < config.ReadRatio {
						// Read operation
						key := fmt.Sprintf("key-%d", rng.Intn(1000))
						_, err = client.Get(context.Background(), &pb.GetRequest{Key: key})
						atomic.AddInt64(&readOps, 1)
					} else {
						// Write operation
						key := fmt.Sprintf("key-%d", rng.Intn(1000))
						_, err = client.Set(context.Background(), &pb.SetRequest{
							Key:   key,
							Value: value,
						})
						atomic.AddInt64(&writeOps, 1)
					}

					latency := time.Since(opStart)
					latencyMu.Lock()
					latencies = append(latencies, latency)
					latencyMu.Unlock()

					atomic.AddInt64(&totalOps, 1)
					if err != nil {
						atomic.AddInt64(&errors, 1)
					}
				}
			}
		}(i)
	}

	wg.Wait()
	actualDuration := time.Since(start)

	return &BenchmarkResult{
		TotalOps:  atomic.LoadInt64(&totalOps),
		ReadOps:   atomic.LoadInt64(&readOps),
		WriteOps:  atomic.LoadInt64(&writeOps),
		Errors:    atomic.LoadInt64(&errors),
		Duration:  actualDuration,
		Latencies: latencies,
	}
}

func generateValue(size int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, size)
	for i := range b {
		b[i] = charset[rand.Intn(len(charset))]
	}
	return string(b)
}

func printResults(result *BenchmarkResult) {
	fmt.Printf("Benchmark Results:\n")
	fmt.Printf("==================\n")
	fmt.Printf("Duration: %v\n", result.Duration)
	fmt.Printf("Total Operations: %d\n", result.TotalOps)
	fmt.Printf("Read Operations: %d\n", result.ReadOps)
	fmt.Printf("Write Operations: %d\n", result.WriteOps)
	fmt.Printf("Errors: %d (%.2f%%)\n", result.Errors, result.ErrorRate()*100)
	fmt.Printf("Throughput: %.2f ops/sec\n", result.OpsPerSecond())
	fmt.Printf("\nLatency Distribution:\n")
	fmt.Printf("  p50: %v\n", result.Percentile(50))
	fmt.Printf("  p95: %v\n", result.Percentile(95))
	fmt.Printf("  p99: %v\n", result.Percentile(99))
	fmt.Printf("  p99.9: %v\n", result.Percentile(99.9))
}
