# Consistency Model and Guarantees

This document describes the consistency model, fault tolerance guarantees, and distributed systems properties of the Go Distributed Cache.

## Consistency Model

### Strong Consistency via Quorum

The system implements **strong consistency** using a quorum-based approach:

- **Replication Factor (R)**: `(N/2) + 1` where N is the number of nodes
- **Write Quorum (W)**: Majority of replicas must acknowledge writes
- **Read Quorum (R)**: Majority of replicas must respond to reads
- **Invariant**: `W + R > N` ensures reads see latest successful writes

### Consistency Guarantees

1. **Linearizability**: All operations appear to execute atomically at some point between their start and completion
2. **Read-your-writes**: After a successful write, subsequent reads by the same client will see that write
3. **Monotonic reads**: Once a client reads a value, subsequent reads will not see older values
4. **Monotonic writes**: Writes by the same client are applied in order

### Conflict Resolution

- **Strategy**: Last-Write-Wins (LWW)
- **Versioning**: Monotonically increasing version numbers per key
- **Ordering**: Version numbers determine the "latest" write

## Fault Tolerance

### Node Failure Tolerance

The system tolerates up to `⌊(N-1)/2⌋` node failures:

| Cluster Size (N) | Replication Factor | Max Failures | Min Nodes for Operation |
|------------------|-------------------|--------------|------------------------|
| 3                | 2                 | 1            | 2                      |
| 5                | 3                 | 2            | 3                      |
| 7                | 4                 | 3            | 4                      |

### Failure Modes

#### Supported Failure Scenarios

1. **Node Crashes**: System continues operating with remaining nodes
2. **Network Partitions**: Majority partition remains available
3. **Temporary Failures**: Nodes can rejoin and resume operation
4. **Graceful Shutdown**: Nodes leave cluster cleanly

#### Unsupported Scenarios (Known Limitations)

1. **Split-Brain**: No automatic resolution of equal-sized partitions
2. **Data Redistribution**: No automatic rebalancing when nodes join/leave
3. **Anti-Entropy**: No background repair of inconsistent replicas
4. **Byzantine Failures**: Assumes nodes fail-stop (no malicious behavior)

### Availability Guarantees

- **Read Availability**: Available when `≥ R` nodes are reachable
- **Write Availability**: Available when `≥ W` nodes are reachable
- **CAP Theorem Position**: CP system (Consistency + Partition tolerance)

## Performance Characteristics

### Latency

- **Local Cache Hit**: Sub-millisecond (in-memory access)
- **Distributed Read**: Network RTT + quorum coordination overhead
- **Distributed Write**: Network RTT + quorum coordination + replication

### Throughput

- **Scaling**: Linear improvement with cluster size for read-heavy workloads
- **Bottlenecks**: Write throughput limited by slowest node in write quorum
- **Sharding**: Multiple cache shards per node reduce contention

### Tail Latency

The system focuses on predictable tail latency through:
- Connection pooling to reduce connection establishment overhead
- Rate limiting to prevent overload
- Timeout controls for bounded response times

## Testing and Verification

### Property Tests

The system includes property-based tests that verify:

1. **Quorum Property**: `W + R > N` ensures read-after-write consistency
2. **Monotonic Versions**: Version numbers increase monotonically per key
3. **Serialization**: Concurrent writes result in consistent final state
4. **Read-Your-Writes**: Immediate reads see previous writes

### Chaos Testing

Integration tests simulate:
- Node failures during operations
- Concurrent load with failures
- Network partition scenarios
- Recovery behavior

### Benchmarking

Performance tests measure:
- Throughput (ops/sec) under various workloads
- Latency distribution (p50, p95, p99, p99.9)
- Scalability across different cluster sizes
- Impact of value sizes on performance

## Operational Considerations

### Monitoring

Key metrics to monitor:
- **Quorum Health**: Number of healthy nodes vs. required quorum
- **Replication Lag**: Time for writes to propagate to all replicas
- **Error Rates**: Failed operations due to insufficient quorum
- **Latency**: Response time distribution

### Configuration

Critical configuration parameters:
- **Cluster Size**: Determines fault tolerance (odd numbers recommended)
- **Timeouts**: Balance between availability and consistency
- **Rate Limits**: Prevent overload and ensure fair resource usage
- **Cache Capacity**: Per-node memory limits

### Deployment Best Practices

1. **Odd Cluster Sizes**: Prevents split-brain scenarios
2. **Geographic Distribution**: Place nodes across failure domains
3. **Resource Allocation**: Ensure adequate CPU/memory per node
4. **Network**: Low-latency, high-bandwidth connections between nodes

## Comparison with Other Systems

### vs. Eventually Consistent Systems (AP)

**Advantages:**
- Strong consistency guarantees
- No complex conflict resolution needed
- Predictable behavior for applications

**Trade-offs:**
- Lower availability during partitions
- Higher latency due to coordination overhead

### vs. Single-Node Systems

**Advantages:**
- Fault tolerance through replication
- Horizontal scalability
- No single point of failure

**Trade-offs:**
- Higher complexity
- Network coordination overhead
- Consistency maintenance costs

## Future Improvements

### Planned Enhancements

1. **Anti-Entropy**: Background repair of inconsistent replicas using merkle trees
2. **Dynamic Rebalancing**: Automatic data redistribution on membership changes
3. **Read Repair**: Detect and fix inconsistencies during read operations
4. **Metrics Export**: Prometheus-compatible metrics endpoint

### Research Directions

1. **Flexible Consistency**: Per-operation consistency level selection
2. **Geo-Replication**: Multi-datacenter deployment with tunable consistency
3. **Compression**: Reduce network overhead for large values
4. **Persistent Storage**: Optional durability with write-ahead logging

## References

- [Dynamo: Amazon's Highly Available Key-value Store](https://www.allthingsdistributed.com/files/amazon-dynamo-sosp2007.pdf)
- [Cassandra: A Decentralized Structured Storage System](https://www.cs.cornell.edu/projects/ladis2009/papers/lakshman-ladis2009.pdf)
- [CAP Theorem](https://en.wikipedia.org/wiki/CAP_theorem)
- [Consistency Models](https://jepsen.io/consistency)