package truenas

import (
	"slices"

	"github.com/prometheus/client_golang/prometheus"
)

const namespace = "truenas"

// poolStates are the pool statuses that truenas_pool_status always reports as 0 or 1, so
// an alert can match a state that has not happened yet. Any other status is reported
// as an additional series.
var poolStates = []string{"ONLINE", "DEGRADED", "FAULTED", "OFFLINE", "UNAVAIL", "REMOVED", "SUSPENDED"}

// metrics holds the descriptors of one device; they carry the device labels and host as
// constant labels.
type metrics struct {
	up, lastSuccess, pollDuration, info, alerts *prometheus.Desc

	poolHealthy, poolStatus, poolSize, poolAllocated, poolFree *prometheus.Desc
	poolScrubLastEnd, poolScrubErrors                          *prometheus.Desc

	vdevStatus, diskStatus, diskErrors *prometheus.Desc
}

func newMetrics(host string, deviceLabels map[string]string) metrics {
	constLabels := prometheus.Labels{}
	for name, value := range deviceLabels {
		constLabels[name] = value
	}
	constLabels["host"] = host

	desc := func(name, help string, variableLabels ...string) *prometheus.Desc {
		return prometheus.NewDesc(prometheus.BuildFQName(namespace, "", name), help, variableLabels, constLabels)
	}

	return metrics{
		up:           desc("up", "1 if the last poll of the TrueNAS API succeeded."),
		lastSuccess:  desc("last_success_timestamp_seconds", "Unix time of the last successful poll."),
		pollDuration: desc("poll_duration_seconds", "Duration of the last poll."),
		info:         desc("info", "Constant 1, labelled with the TrueNAS version and hostname.", "version", "hostname"),
		alerts:       desc("alerts", "Number of non-dismissed TrueNAS alerts.", "level", "klass"),

		poolHealthy:      desc("pool_healthy", "1 if the pool reports itself healthy.", "pool"),
		poolStatus:       desc("pool_status", "1 for the current pool status, 0 for the other well-known statuses.", "pool", "status"),
		poolSize:         desc("pool_size_bytes", "Total pool size.", "pool"),
		poolAllocated:    desc("pool_allocated_bytes", "Allocated space in the pool.", "pool"),
		poolFree:         desc("pool_free_bytes", "Free space in the pool.", "pool"),
		poolScrubLastEnd: desc("pool_scrub_last_end_timestamp_seconds", "Unix time the last scrub ended.", "pool"),
		poolScrubErrors:  desc("pool_scrub_errors", "Errors found by the last scrub.", "pool"),

		vdevStatus: desc("vdev_status", "1 for the current status of a top-level vdev.", "pool", "vdev", "vdev_type", "role", "status"),
		diskStatus: desc("disk_status", "1 for the current status of a disk in a vdev.", "pool", "vdev", "disk", "status"),
		diskErrors: desc("disk_errors", "Errors since the last zpool clear, not a monotonic counter.", "pool", "disk", "kind"),
	}
}

func (d *Device) Describe(chan<- *prometheus.Desc) {
	// Intentionally empty: an unchecked collector, because the set of series changes with the pools.
}

func (d *Device) Collect(ch chan<- prometheus.Metric) {
	d.mu.Lock()
	defer d.mu.Unlock()

	m := d.metrics
	gauge := func(desc *prometheus.Desc, value float64, labelValues ...string) {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value, labelValues...)
	}

	up := 0.0
	if d.snapshot != nil {
		up = 1
	}
	gauge(m.up, up)
	gauge(m.pollDuration, d.pollDuration.Seconds())
	if !d.lastSuccess.IsZero() {
		gauge(m.lastSuccess, float64(d.lastSuccess.UnixNano())/1e9)
	}
	if d.snapshot == nil {
		return
	}

	if info := d.snapshot.info; info != nil {
		gauge(m.info, 1, info.Version, info.Hostname)
	}
	for _, pool := range d.snapshot.pools {
		d.collectPool(gauge, pool)
	}
	d.collectAlerts(gauge)
}

type gaugeFunc func(desc *prometheus.Desc, value float64, labelValues ...string)

func (d *Device) collectPool(gauge gaugeFunc, pool Pool) {
	m := d.metrics

	gauge(m.poolHealthy, boolToFloat(pool.Healthy), pool.Name)
	for _, state := range poolStates {
		gauge(m.poolStatus, boolToFloat(pool.Status == state), pool.Name, state)
	}
	if !slices.Contains(poolStates, pool.Status) {
		gauge(m.poolStatus, 1, pool.Name, pool.Status)
	}
	gauge(m.poolSize, float64(pool.Size), pool.Name)
	gauge(m.poolAllocated, float64(pool.Allocated), pool.Name)
	gauge(m.poolFree, float64(pool.Free), pool.Name)

	// While a scrub runs it has no end time yet; the previous result is not reported then.
	if scan := pool.Scan; scan != nil && scan.Function == "SCRUB" && scan.EndTime != nil && !scan.EndTime.IsZero() {
		gauge(m.poolScrubLastEnd, float64(scan.EndTime.Unix()), pool.Name)
		gauge(m.poolScrubErrors, float64(scan.Errors), pool.Name)
	}

	if pool.Topology == nil {
		return
	}
	roles := []struct {
		name  string
		vdevs []Vdev
	}{
		{"data", pool.Topology.Data},
		{"cache", pool.Topology.Cache},
		{"log", pool.Topology.Log},
		{"spare", pool.Topology.Spare},
		{"special", pool.Topology.Special},
		{"dedup", pool.Topology.Dedup},
	}
	// An in-use hot spare is listed twice: below its spare-N vdev and in the spare role.
	// Its error counts are reported once, or the duplicate series would fail the scrape.
	disksWithErrors := map[string]bool{}
	for _, role := range roles {
		for _, vdev := range role.vdevs {
			gauge(m.vdevStatus, 1, pool.Name, vdev.Name, vdev.Type, role.name, vdev.Status)
			d.collectDisks(gauge, disksWithErrors, pool.Name, vdev.Name, vdev)
		}
	}
}

// collectDisks reports the leaves below a top-level vdev. A single-disk vdev is its own leaf.
func (d *Device) collectDisks(gauge gaugeFunc, disksWithErrors map[string]bool, pool, vdevName string, node Vdev) {
	if len(node.Children) > 0 {
		for _, child := range node.Children {
			d.collectDisks(gauge, disksWithErrors, pool, vdevName, child)
		}
		return
	}

	m := d.metrics
	// A disk that is gone has no kernel name; its vdev name is then its guid.
	disk := node.Disk
	if disk == "" {
		disk = node.Name
	}
	gauge(m.diskStatus, 1, pool, vdevName, disk, node.Status)
	if disksWithErrors[disk] {
		return
	}
	disksWithErrors[disk] = true
	gauge(m.diskErrors, float64(node.Stats.ReadErrors), pool, disk, "read")
	gauge(m.diskErrors, float64(node.Stats.WriteErrors), pool, disk, "write")
	gauge(m.diskErrors, float64(node.Stats.ChecksumErrors), pool, disk, "checksum")
}

func (d *Device) collectAlerts(gauge gaugeFunc) {
	type alertKey struct{ level, klass string }

	counts := map[alertKey]int{}
	for _, alert := range d.snapshot.alerts {
		if !alert.Dismissed {
			counts[alertKey{alert.Level, alert.Klass}]++
		}
	}
	for key, count := range counts {
		gauge(d.metrics.alerts, float64(count), key.level, key.klass)
	}
}

func boolToFloat(b bool) float64 {
	if b {
		return 1
	}

	return 0
}
