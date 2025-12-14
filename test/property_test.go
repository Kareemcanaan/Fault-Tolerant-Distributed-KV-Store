package test

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/marvinlanhenke/go-distributed-cache/internal/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Property: If W + R > N, then read sees latest successful write
func TestQuorumProperty_ReadAfterWrite(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping property test in short mode")
	}

	// Connect to 3-node cluster (N=3, W=2, R=2, so W+R=4 > N=3)
	nodes := []string{"localhost:8080", "localhost:8081", "localhost:8082"}
	clients := connectToCluster(t, nodes)
	defer closeConnections(clients)

	ctx := context.Background()

	// Property test: Run many iterations with random keys
	for i := 0; i < 50; i++ {
		key := fmt.Sprintf("property-test-%d-%d", time.Now().UnixNano(), i)
		value := fmt.Sprintf("value-%d", rand.Intn(10000))

		// Write to random node
		writeNode := rand.Intn(len(clients))
		_, err := clients[writeNode].client.Set(ctx, &pb.SetRequest{
			Key:   key,
			Value: value,
		})
		require.NoError(t, err, "Write should succeed with quorum")

		// Small delay to allow replication
		time.Sleep(10 * time.Millisecond)

		// Read from random node - should see the written value
		readNode := rand.Intn(len(clients))
		resp, err := clients[readNode].client.Get(ctx, &pb.GetRequest{Key: key})
		require.NoError(t, err, "Read should succeed with quorum")
		require.Equal(t, value, resp.Value, "Read should see latest write (iteration %d)", i)
	}
}

// Property: Monotonic version numbers per key
func TestQuorumProperty_MonotonicVersions(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping property test in short mode")
	}

	clients := connectToCluster(t, []string{"localhost:8080"})
	defer closeConnections(clients)

	ctx := context.Background()
	key := fmt.Sprintf("monotonic-test-%d", time.Now().UnixNano())

	var lastVersion uint32 = 0

	// Property: Each write should increase the version number
	for i := 0; i < 20; i++ {
		value := fmt.Sprintf("value-%d", i)

		_, err := clients[0].client.Set(ctx, &pb.SetRequest{
			Key:   key,
			Value: value,
		})
		require.NoError(t, err)

		resp, err := clients[0].client.Get(ctx, &pb.GetRequest{Key: key})
		require.NoError(t, err)
		require.Greater(t, resp.Version, lastVersion, "Version must be monotonically increasing")

		lastVersion = resp.Version
	}
}

// Property: Concurrent writes to same key should be serializable
func TestQuorumProperty_ConcurrentWritesSerialization(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping property test in short mode")
	}

	clients := connectToCluster(t, []string{"localhost:8080", "localhost:8081", "localhost:8082"})
	defer closeConnections(clients)

	ctx := context.Background()
	key := fmt.Sprintf("concurrent-test-%d", time.Now().UnixNano())

	// Property: Concurrent writes should result in one final value
	var wg sync.WaitGroup
	numWriters := 10
	values := make([]string, numWriters)

	// Start concurrent writers
	for i := 0; i < numWriters; i++ {
		values[i] = fmt.Sprintf("writer-%d-value", i)
		wg.Add(1)

		go func(writerID int, value string) {
			defer wg.Done()
			client := clients[writerID%len(clients)]
			client.client.Set(ctx, &pb.SetRequest{
				Key:   key,
				Value: value,
			})
		}(i, values[i])
	}

	wg.Wait()

	// Give time for all writes to complete and replicate
	time.Sleep(200 * time.Millisecond)

	// Property: All nodes should see the same final value
	var finalValue string
	var finalVersion uint32

	for i, client := range clients {
		resp, err := client.client.Get(ctx, &pb.GetRequest{Key: key})
		require.NoError(t, err, "Node %d should be able to read", i)

		if i == 0 {
			finalValue = resp.Value
			finalVersion = resp.Version
		} else {
			require.Equal(t, finalValue, resp.Value, "All nodes should see same final value")
			require.Equal(t, finalVersion, resp.Version, "All nodes should see same final version")
		}
	}

	// The final value should be one of the written values
	found := false
	for _, value := range values {
		if finalValue == value {
			found = true
			break
		}
	}
	require.True(t, found, "Final value should be one of the written values")
}

// Property: Read-your-writes consistency
func TestQuorumProperty_ReadYourWrites(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping property test in short mode")
	}

	clients := connectToCluster(t, []string{"localhost:8080"})
	defer closeConnections(clients)

	ctx := context.Background()
	client := clients[0].client

	// Property: After a successful write, immediate read should see that write
	for i := 0; i < 30; i++ {
		key := fmt.Sprintf("read-your-writes-%d-%d", time.Now().UnixNano(), i)
		value := fmt.Sprintf("value-%d", i)

		// Write
		_, err := client.Set(ctx, &pb.SetRequest{
			Key:   key,
			Value: value,
		})
		require.NoError(t, err)

		// Immediate read should see the write
		resp, err := client.Get(ctx, &pb.GetRequest{Key: key})
		require.NoError(t, err)
		require.Equal(t, value, resp.Value, "Should read your own write (iteration %d)", i)
	}
}

// Property: Idempotent operations
func TestQuorumProperty_IdempotentOperations(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping property test in short mode")
	}

	clients := connectToCluster(t, []string{"localhost:8080"})
	defer closeConnections(clients)

	ctx := context.Background()
	client := clients[0].client

	key := fmt.Sprintf("idempotent-test-%d", time.Now().UnixNano())
	value := "idempotent-value"

	// Property: Multiple identical writes should be idempotent in terms of final state
	var firstVersion uint32

	for i := 0; i < 5; i++ {
		_, err := client.Set(ctx, &pb.SetRequest{
			Key:   key,
			Value: value,
		})
		require.NoError(t, err)

		resp, err := client.Get(ctx, &pb.GetRequest{Key: key})
		require.NoError(t, err)
		require.Equal(t, value, resp.Value, "Value should remain consistent")

		if i == 0 {
			firstVersion = resp.Version
		} else {
			// Version should increase (not truly idempotent, but consistent behavior)
			require.Greater(t, resp.Version, firstVersion, "Version should increase with each write")
		}
	}
}

// Helper types and functions
type ClientConnection struct {
	client pb.CacheServiceClient
	conn   *grpc.ClientConn
}

func connectToCluster(t *testing.T, nodes []string) []*ClientConnection {
	var clients []*ClientConnection

	for _, addr := range nodes {
		conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			t.Skipf("Cannot connect to %s: %v (cluster not running?)", addr, err)
		}

		clients = append(clients, &ClientConnection{
			client: pb.NewCacheServiceClient(conn),
			conn:   conn,
		})
	}

	return clients
}

func closeConnections(clients []*ClientConnection) {
	for _, client := range clients {
		if client.conn != nil {
			client.conn.Close()
		}
	}
}
