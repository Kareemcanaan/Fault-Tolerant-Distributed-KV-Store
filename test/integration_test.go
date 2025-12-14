package test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/marvinlanhenke/go-distributed-cache/internal/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// TestQuorumConsistency tests that quorum reads always see the latest successful write
// This test assumes a 3-node cluster is running on localhost:8080, :8081, :8082
func TestQuorumConsistency(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	// Connect to cluster nodes
	nodes := []string{"localhost:8080", "localhost:8081", "localhost:8082"}
	clients := make([]pb.CacheServiceClient, len(nodes))
	conns := make([]*grpc.ClientConn, len(nodes))

	for i, addr := range nodes {
		conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			t.Skipf("Cannot connect to %s: %v (cluster not running?)", addr, err)
		}
		conns[i] = conn
		clients[i] = pb.NewCacheServiceClient(conn)
	}

	defer func() {
		for _, conn := range conns {
			if conn != nil {
				conn.Close()
			}
		}
	}()

	ctx := context.Background()
	key := fmt.Sprintf("consistency-test-%d", time.Now().UnixNano())

	// Write initial value
	initialValue := "initial-value"
	_, err := clients[0].Set(ctx, &pb.SetRequest{
		Key:   key,
		Value: initialValue,
	})
	require.NoError(t, err)

	// Give time for replication
	time.Sleep(100 * time.Millisecond)

	// Verify all nodes can read the value
	for i, client := range clients {
		resp, err := client.Get(ctx, &pb.GetRequest{Key: key})
		require.NoError(t, err, "Node %d failed to read", i)
		require.Equal(t, initialValue, resp.Value)
	}

	// Update the value from a different node
	updatedValue := "updated-value"
	_, err = clients[1].Set(ctx, &pb.SetRequest{
		Key:   key,
		Value: updatedValue,
	})
	require.NoError(t, err)

	// Give time for replication
	time.Sleep(100 * time.Millisecond)

	// All subsequent reads should see the updated value
	for i, client := range clients {
		resp, err := client.Get(ctx, &pb.GetRequest{Key: key})
		require.NoError(t, err, "Node %d failed to read after update", i)
		require.Equal(t, updatedValue, resp.Value)
	}
}

// TestConcurrentOperations tests system behavior under concurrent load
func TestConcurrentOperations(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	// Connect to cluster
	nodes := []string{"localhost:8080", "localhost:8081", "localhost:8082"}
	clients := make([]pb.CacheServiceClient, len(nodes))
	conns := make([]*grpc.ClientConn, len(nodes))

	for i, addr := range nodes {
		conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			t.Skipf("Cannot connect to %s: %v (cluster not running?)", addr, err)
		}
		conns[i] = conn
		clients[i] = pb.NewCacheServiceClient(conn)
	}

	defer func() {
		for _, conn := range conns {
			if conn != nil {
				conn.Close()
			}
		}
	}()

	ctx := context.Background()

	var (
		successfulWrites int64
		successfulReads  int64
		failedWrites     int64
		failedReads      int64
	)

	// Start concurrent operations
	var wg sync.WaitGroup
	done := make(chan struct{})

	// Stop after duration
	go func() {
		time.Sleep(10 * time.Second)
		close(done)
	}()

	// Writers
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			client := clients[workerID%len(clients)]

			for j := 0; ; j++ {
				select {
				case <-done:
					return
				default:
					key := fmt.Sprintf("concurrent-key-%d-%d", workerID, j)
					value := fmt.Sprintf("value-%d-%d", workerID, j)

					_, err := client.Set(ctx, &pb.SetRequest{
						Key:   key,
						Value: value,
					})

					if err != nil {
						atomic.AddInt64(&failedWrites, 1)
					} else {
						atomic.AddInt64(&successfulWrites, 1)
					}

					time.Sleep(10 * time.Millisecond)
				}
			}
		}(i)
	}

	// Readers
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			client := clients[workerID%len(clients)]

			for j := 0; ; j++ {
				select {
				case <-done:
					return
				default:
					key := fmt.Sprintf("concurrent-key-%d-%d", workerID%5, j%10)

					_, err := client.Get(ctx, &pb.GetRequest{Key: key})

					if err != nil {
						atomic.AddInt64(&failedReads, 1)
					} else {
						atomic.AddInt64(&successfulReads, 1)
					}

					time.Sleep(15 * time.Millisecond)
				}
			}
		}(i)
	}

	wg.Wait()

	t.Logf("Concurrent operations results:")
	t.Logf("  Successful writes: %d", atomic.LoadInt64(&successfulWrites))
	t.Logf("  Failed writes: %d", atomic.LoadInt64(&failedWrites))
	t.Logf("  Successful reads: %d", atomic.LoadInt64(&successfulReads))
	t.Logf("  Failed reads: %d", atomic.LoadInt64(&failedReads))

	// Should have mostly successful operations
	require.Greater(t, atomic.LoadInt64(&successfulWrites), int64(100), "Should have many successful writes")
	require.Greater(t, atomic.LoadInt64(&successfulReads), int64(50), "Should have many successful reads")

	// Error rate should be low
	totalWrites := atomic.LoadInt64(&successfulWrites) + atomic.LoadInt64(&failedWrites)
	if totalWrites > 0 {
		errorRate := float64(atomic.LoadInt64(&failedWrites)) / float64(totalWrites)
		require.Less(t, errorRate, 0.1, "Write error rate should be less than 10%")
	}
}

// TestVersionMonotonicity tests that versions are monotonically increasing per key
func TestVersionMonotonicity(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	// Connect to cluster
	conn, err := grpc.NewClient("localhost:8080", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Skipf("Cannot connect to localhost:8080: %v (cluster not running?)", err)
	}
	defer conn.Close()

	client := pb.NewCacheServiceClient(conn)
	ctx := context.Background()
	key := fmt.Sprintf("version-test-%d", time.Now().UnixNano())

	var lastVersion uint32 = 0

	// Perform multiple writes and verify version increases
	for i := 0; i < 10; i++ {
		value := fmt.Sprintf("value-%d", i)

		_, err := client.Set(ctx, &pb.SetRequest{
			Key:   key,
			Value: value,
		})
		require.NoError(t, err)

		// Small delay to ensure write completes
		time.Sleep(50 * time.Millisecond)

		// Read and verify version
		resp, err := client.Get(ctx, &pb.GetRequest{Key: key})
		require.NoError(t, err)
		require.Equal(t, value, resp.Value)
		require.GreaterOrEqual(t, resp.Version, lastVersion, "Version should be monotonically increasing")

		lastVersion = resp.Version
	}
}
