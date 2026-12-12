package truenas

import (
	"context"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

// DeviceConfig describes one TrueNAS system to monitor.
type DeviceConfig struct {
	Host               string
	APIKey             string
	InsecureSkipVerify bool
	Interval           time.Duration
	// Timeout bounds a whole poll including connecting and logging in.
	Timeout time.Duration
	Labels  map[string]string
}

// snapshot is everything one successful poll learned. It is replaced as a whole, so
// pools, disks or alerts that vanished from TrueNAS vanish from the metrics too.
type snapshot struct {
	pools  []Pool
	alerts []Alert
	// info is nil when system.info could not be read.
	info *SystemInfo
}

// Device polls one TrueNAS system and is itself the prometheus.Collector for the result.
type Device struct {
	config  DeviceConfig
	client  *Client
	metrics metrics

	mu           sync.Mutex
	snapshot     *snapshot // nil unless the last poll succeeded
	lastSuccess  time.Time
	pollDuration time.Duration
}

func NewDevice(config DeviceConfig) *Device {
	return &Device{
		config:  config,
		client:  NewClient(config.Host, config.APIKey, config.InsecureSkipVerify),
		metrics: newMetrics(config.Host, config.Labels),
	}
}

func (d *Device) Name() string { return d.config.Host }

func (d *Device) Interval() time.Duration { return d.config.Interval }

// Poll refreshes the snapshot. A failed poll drops it, so the pool series disappear
// instead of being served stale.
func (d *Device) Poll() error {
	ctx, cancel := context.WithTimeout(context.Background(), d.config.Timeout)
	defer cancel()

	start := time.Now()
	snap, err := d.fetch(ctx)
	duration := time.Since(start)

	d.mu.Lock()
	defer d.mu.Unlock()
	d.pollDuration = duration
	d.snapshot = snap
	if err == nil {
		d.lastSuccess = time.Now()
	}

	return err
}

func (d *Device) fetch(ctx context.Context) (*snapshot, error) {
	pools, err := d.client.Pools(ctx)
	if err != nil {
		return nil, err
	}
	alerts, err := d.client.Alerts(ctx)
	if err != nil {
		return nil, err
	}

	snap := &snapshot{pools: pools, alerts: alerts}
	// The version is a nicety; it must not take the pool metrics down with it.
	if info, err := d.client.SystemInfo(ctx); err != nil {
		log.Warn().Err(err).Str("device", d.Name()).Msg("reading system.info failed")
	} else {
		snap.info = &info
	}

	return snap, nil
}
