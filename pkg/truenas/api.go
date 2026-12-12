package truenas

import (
	"context"
	"encoding/json"
	"time"
)

// Timestamp is a point in time as TrueNAS serializes datetimes over JSON-RPC:
// {"$date": <epoch milliseconds>}. Some results carry an RFC 3339 string instead.
type Timestamp struct {
	time.Time
}

func (t *Timestamp) UnmarshalJSON(data []byte) error {
	var wrapped struct {
		Date *int64 `json:"$date"`
	}
	if err := json.Unmarshal(data, &wrapped); err == nil && wrapped.Date != nil {
		t.Time = time.UnixMilli(*wrapped.Date)
		return nil
	}

	var text *string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	if text == nil {
		return nil
	}

	parsed, err := time.Parse(time.RFC3339, *text)
	t.Time = parsed

	return err
}

// Pool is the part of a pool.query result the exporter uses.
type Pool struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Healthy   bool   `json:"healthy"`
	Size      uint64 `json:"size"`
	Allocated uint64 `json:"allocated"`
	Free      uint64 `json:"free"`
	Scan      *Scan  `json:"scan"`
	// Topology is null for pools that are not imported.
	Topology *Topology `json:"topology"`
}

type Scan struct {
	Function string     `json:"function"`
	State    string     `json:"state"`
	EndTime  *Timestamp `json:"end_time"`
	Errors   uint64     `json:"errors"`
}

// Topology holds the vdevs of each role in a pool.
type Topology struct {
	Data    []Vdev `json:"data"`
	Cache   []Vdev `json:"cache"`
	Log     []Vdev `json:"log"`
	Spare   []Vdev `json:"spare"`
	Special []Vdev `json:"special"`
	Dedup   []Vdev `json:"dedup"`
}

// Vdev is a node of the pool tree: a top-level vdev (mirror, raidz, a single disk) or a
// leaf disk below it.
type Vdev struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	GUID   string `json:"guid"`
	Status string `json:"status"`
	// Disk is the kernel disk name (e.g. "sda"); empty when the disk is gone.
	Disk     string    `json:"disk"`
	Stats    VdevStats `json:"stats"`
	Children []Vdev    `json:"children"`
}

type VdevStats struct {
	ReadErrors     uint64 `json:"read_errors"`
	WriteErrors    uint64 `json:"write_errors"`
	ChecksumErrors uint64 `json:"checksum_errors"`
}

// Alert is an entry of alert.list.
type Alert struct {
	Klass     string `json:"klass"`
	Level     string `json:"level"`
	Dismissed bool   `json:"dismissed"`
}

type SystemInfo struct {
	Version  string `json:"version"`
	Hostname string `json:"hostname"`
}

func (c *Client) Pools(ctx context.Context) ([]Pool, error) {
	var pools []Pool
	err := c.Call(ctx, "pool.query", []any{}, &pools)

	return pools, err
}

func (c *Client) Alerts(ctx context.Context) ([]Alert, error) {
	var alerts []Alert
	err := c.Call(ctx, "alert.list", []any{}, &alerts)

	return alerts, err
}

func (c *Client) SystemInfo(ctx context.Context) (SystemInfo, error) {
	var info SystemInfo
	err := c.Call(ctx, "system.info", []any{}, &info)

	return info, err
}
