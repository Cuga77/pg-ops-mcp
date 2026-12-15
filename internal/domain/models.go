package domain

import "time"

type SlowQuery struct {
	Database       string  `json:"database"`
	QueryID        int64   `json:"query_id"`
	Query          string  `json:"query"`
	Calls          int64   `json:"calls"`
	TotalExecMs    float64 `json:"total_exec_ms"`
	MeanExecMs     float64 `json:"mean_exec_ms"`
	MaxExecMs      float64 `json:"max_exec_ms"`
	Rows           int64   `json:"rows"`
	SharedBlksHit  int64   `json:"shared_blks_hit"`
	SharedBlksRead int64   `json:"shared_blks_read"`
}

type LockInfo struct {
	BlockedPID     int32    `json:"blocked_pid"`
	BlockedUser    string   `json:"blocked_user"`
	BlockedQuery   string   `json:"blocked_query"`
	BlockedWaitSec *float64 `json:"blocked_wait_sec"`
	BlockingPID    int32    `json:"blocking_pid"`
	BlockingUser   string   `json:"blocking_user"`
	BlockingQuery  string   `json:"blocking_query"`
	BlockingState  string   `json:"blocking_state"`
}

type LongTransaction struct {
	PID         int32   `json:"pid"`
	Username    string  `json:"username"`
	State       string  `json:"state"`
	DurationSec float64 `json:"duration_sec"`
	Query       string  `json:"query"`
}

type DeadTupleStat struct {
	SchemaName     string     `json:"schema_name"`
	TableName      string     `json:"table_name"`
	LiveTuples     int64      `json:"live_tuples"`
	DeadTuples     int64      `json:"dead_tuples"`
	DeadRatioPct   float64    `json:"dead_ratio_pct"`
	LastAutoVac    *time.Time `json:"last_autovacuum,omitempty"`
	TotalSizeBytes int64      `json:"total_size_bytes"`
}

type LocksAndBloatReport struct {
	Database         string            `json:"database"`
	CollectedAt      time.Time         `json:"collected_at"`
	ActiveLocks      []LockInfo        `json:"active_locks"`
	LongTransactions []LongTransaction `json:"long_transactions"`
	DeadTupleStats   []DeadTupleStat   `json:"dead_tuple_stats"`
	Warnings         []string          `json:"warnings,omitempty"`
}

type ConsumerLag struct {
	Stream         string `json:"stream"`
	Consumer       string `json:"consumer"`
	NumPending     uint64 `json:"num_pending"`
	NumAckPending  int    `json:"num_ack_pending"`
	NumRedelivered int    `json:"num_redelivered"`
	NumWaiting     int    `json:"num_waiting"`
}

type StreamSummary struct {
	Name      string        `json:"name"`
	Messages  uint64        `json:"messages"`
	Bytes     uint64        `json:"bytes"`
	Consumers []ConsumerLag `json:"consumers"`
}

type BrokerLagReport struct {
	Broker      string          `json:"broker"`
	CollectedAt time.Time       `json:"collected_at"`
	Streams     []StreamSummary `json:"streams"`
}

type TableOverview struct {
	SchemaName string   `json:"schema_name"`
	TableName  string   `json:"table_name"`
	ApproxRows int64    `json:"approx_rows"`
	Indexes    []string `json:"indexes"`
}

type SchemaOverview struct {
	Database    string          `json:"database"`
	CollectedAt time.Time       `json:"collected_at"`
	Tables      []TableOverview `json:"tables"`
}
