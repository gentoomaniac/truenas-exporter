package truenas

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func newTestDevice(t *testing.T, server *fakeServer) (*Device, *prometheus.Registry) {
	t.Helper()

	device := NewDevice(DeviceConfig{
		Host:               server.host(),
		APIKey:             testAPIKey,
		InsecureSkipVerify: true,
		Interval:           time.Minute,
		Timeout:            5 * time.Second,
		Labels:             map[string]string{"site": "home"},
	})
	t.Cleanup(device.client.Close)

	registry := prometheus.NewPedanticRegistry()
	registry.MustRegister(device)

	return device, registry
}

// samples returns the values of all series of a metric, keyed by their sorted "name=value" labels.
func samples(t *testing.T, registry *prometheus.Registry, name string) map[string]float64 {
	t.Helper()

	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]float64{}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.Metric {
			result[labelString(metric.Label)] = metric.GetGauge().GetValue()
		}
	}

	return result
}

func labelString(labels []*dto.LabelPair) string {
	pairs := make([]string, 0, len(labels))
	for _, label := range labels {
		pairs = append(pairs, label.GetName()+"="+label.GetValue())
	}
	slices.Sort(pairs)

	return strings.Join(pairs, ",")
}

func expectSample(t *testing.T, registry *prometheus.Registry, name, labels string, want float64) {
	t.Helper()

	// Order of the label pairs is the registry's business, not the test's.
	pairs := strings.Split(labels, ",")
	slices.Sort(pairs)
	labels = strings.Join(pairs, ",")

	got, ok := samples(t, registry, name)[labels]
	if !ok {
		t.Errorf("%s{%s} not found, have %v", name, labels, samples(t, registry, name))
	} else if got != want {
		t.Errorf("%s{%s} = %v, want %v", name, labels, got, want)
	}
}

func TestPollExposesDegradedPool(t *testing.T) {
	server := newFakeServer(t)
	device, registry := newTestDevice(t, server)

	if err := device.Poll(); err != nil {
		t.Fatal(err)
	}

	host := "host=" + server.host()
	expectSample(t, registry, "truenas_up", "host="+server.host()+",site=home", 1)

	pool := host + ",pool=tank,site=home"
	expectSample(t, registry, "truenas_pool_healthy", "host="+server.host()+",pool=tank,site=home", 0)
	expectSample(t, registry, "truenas_pool_status", host+",pool=tank,site=home,status=DEGRADED", 1)
	expectSample(t, registry, "truenas_pool_status", host+",pool=tank,site=home,status=ONLINE", 0)
	expectSample(t, registry, "truenas_pool_size_bytes", pool, 1000)
	expectSample(t, registry, "truenas_pool_allocated_bytes", pool, 850)
	expectSample(t, registry, "truenas_pool_free_bytes", pool, 150)
	expectSample(t, registry, "truenas_pool_scrub_last_end_timestamp_seconds", pool, 1765003600)
	expectSample(t, registry, "truenas_pool_scrub_errors", pool, 2)

	expectSample(t, registry, "truenas_vdev_status",
		host+",pool=tank,role=data,site=home,status=DEGRADED,vdev=mirror-0,vdev_type=MIRROR", 1)
	expectSample(t, registry, "truenas_vdev_status",
		host+",pool=tank,role=cache,site=home,status=ONLINE,vdev=nvme0n1p1,vdev_type=DISK", 1)
	expectSample(t, registry, "truenas_disk_status",
		host+",disk=sda,pool=tank,site=home,status=ONLINE,vdev=mirror-0", 1)
	expectSample(t, registry, "truenas_disk_status",
		host+",disk=4001,pool=tank,site=home,status=REMOVED,vdev=mirror-0", 1)
	expectSample(t, registry, "truenas_disk_errors", host+",disk=4001,kind=checksum,pool=tank,site=home", 5)
	expectSample(t, registry, "truenas_disk_errors", host+",disk=4001,kind=read,pool=tank,site=home", 3)

	// boot-pool has no scan and a bare DISK vdev, which is its own leaf.
	expectSample(t, registry, "truenas_pool_healthy", host+",pool=boot-pool,site=home", 1)
	expectSample(t, registry, "truenas_disk_status", host+",disk=sde,pool=boot-pool,site=home,status=ONLINE,vdev=sde3", 1)
	if got := samples(t, registry, "truenas_pool_scrub_errors"); len(got) != 1 {
		t.Errorf("only tank has a scrub result, got %v", got)
	}

	expectSample(t, registry, "truenas_alerts", host+",klass=VolumeStatus,level=CRITICAL,site=home", 2)
	expectSample(t, registry, "truenas_alerts", host+",klass=ScrubFinished,level=INFO,site=home", 1)
	if got := samples(t, registry, "truenas_alerts"); len(got) != 2 {
		t.Errorf("dismissed alerts must not be counted, got %v", got)
	}
	expectSample(t, registry, "truenas_info", host+",hostname=nas,site=home,version=TrueNAS-SCALE-25.04.2", 1)

	if got := samples(t, registry, "truenas_last_success_timestamp_seconds"); len(got) != 1 {
		t.Errorf("expected a last success timestamp, got %v", got)
	}
}

func TestFailedPollDropsPoolSeries(t *testing.T) {
	server := newFakeServer(t)
	device, registry := newTestDevice(t, server)

	if err := device.Poll(); err != nil {
		t.Fatal(err)
	}
	server.setFailing("pool.query", true)
	if err := device.Poll(); err == nil {
		t.Fatal("expected the poll to fail")
	}

	expectSample(t, registry, "truenas_up", "host="+server.host()+",site=home", 0)
	for _, name := range []string{
		"truenas_pool_healthy", "truenas_pool_status", "truenas_vdev_status",
		"truenas_disk_status", "truenas_disk_errors", "truenas_alerts", "truenas_info",
	} {
		if got := samples(t, registry, name); len(got) != 0 {
			t.Errorf("%s must be gone after a failed poll, got %v", name, got)
		}
	}
	if got := samples(t, registry, "truenas_last_success_timestamp_seconds"); len(got) != 1 {
		t.Errorf("the last success timestamp stays, got %v", got)
	}

	server.setFailing("pool.query", false)
	if err := device.Poll(); err != nil {
		t.Fatalf("expected recovery, got %v", err)
	}
	expectSample(t, registry, "truenas_up", "host="+server.host()+",site=home", 1)
}

func TestVanishedPoolDisappears(t *testing.T) {
	server := newFakeServer(t)
	device, registry := newTestDevice(t, server)

	if err := device.Poll(); err != nil {
		t.Fatal(err)
	}
	server.setResult("pool.query", "[]")
	if err := device.Poll(); err != nil {
		t.Fatal(err)
	}

	if got := samples(t, registry, "truenas_pool_healthy"); len(got) != 0 {
		t.Errorf("pools are gone, got %v", got)
	}
}

func TestPollSurvivesMissingSystemInfo(t *testing.T) {
	server := newFakeServer(t)
	server.setFailing("system.info", true)
	device, registry := newTestDevice(t, server)

	if err := device.Poll(); err != nil {
		t.Fatal(err)
	}
	expectSample(t, registry, "truenas_up", "host="+server.host()+",site=home", 1)
	if got := samples(t, registry, "truenas_info"); len(got) != 0 {
		t.Errorf("no info expected, got %v", got)
	}
}

func TestPollTimeoutFails(t *testing.T) {
	device := NewDevice(DeviceConfig{
		Host:     "127.0.0.1:1",
		APIKey:   testAPIKey,
		Interval: time.Minute,
		Timeout:  time.Second,
	})
	if err := device.Poll(); err == nil {
		t.Fatal("expected a connection failure")
	}
}

const sparePool = `[{
  "name": "tank", "status": "DEGRADED", "healthy": false, "size": 10, "allocated": 5, "free": 5, "scan": null,
  "topology": {
    "data": [{
      "name": "mirror-0", "type": "MIRROR", "guid": "1", "status": "DEGRADED", "children": [
        {"name": "sda2", "type": "DISK", "guid": "2", "status": "FAULTED", "disk": "sda",
         "stats": {"read_errors": 9, "write_errors": 0, "checksum_errors": 0}},
        {"name": "spare-0", "type": "SPARE", "guid": "3", "status": "DEGRADED", "children": [
          {"name": "sdb2", "type": "DISK", "guid": "4", "status": "ONLINE", "disk": "sdb",
           "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}},
          {"name": "sdf2", "type": "DISK", "guid": "5", "status": "ONLINE", "disk": "sdf",
           "stats": {"read_errors": 1, "write_errors": 0, "checksum_errors": 0}}
        ]}
      ]
    }],
    "spare": [
      {"name": "sdf2", "type": "DISK", "guid": "5", "status": "INUSE", "disk": "sdf",
       "stats": {"read_errors": 1, "write_errors": 0, "checksum_errors": 0}}
    ],
    "cache": [], "log": [], "special": [], "dedup": []
  }
}]`

func TestInUseSpareIsListedTwiceWithoutBreakingTheScrape(t *testing.T) {
	server := newFakeServer(t)
	server.setResult("pool.query", sparePool)
	device, registry := newTestDevice(t, server)

	if err := device.Poll(); err != nil {
		t.Fatal(err)
	}

	// samples fails the test when Gather reports duplicate series.
	host := "host=" + server.host() + ",pool=tank,site=home"
	expectSample(t, registry, "truenas_disk_errors", host+",disk=sdf,kind=read", 1)
	expectSample(t, registry, "truenas_disk_status", host+",disk=sdf,status=ONLINE,vdev=mirror-0", 1)
	expectSample(t, registry, "truenas_disk_status", host+",disk=sdf,status=INUSE,vdev=sdf2", 1)
	expectSample(t, registry, "truenas_vdev_status", host+",role=spare,status=INUSE,vdev=sdf2,vdev_type=DISK", 1)
	if got := len(samples(t, registry, "truenas_disk_errors")); got != 9 {
		t.Errorf("expected 3 kinds for each of sda, sdb and sdf, got %d series", got)
	}
}

const oddPools = `[
  {"name": "exported", "status": "WEIRD", "healthy": false, "size": null, "allocated": null, "free": null,
   "scan": null, "topology": null},
  {"name": "fast", "status": "ONLINE", "healthy": true, "size": 10, "allocated": 1, "free": 9, "scan": null,
   "topology": {
     "data": [],
     "log": [{"name": "mirror-1", "type": "MIRROR", "guid": "1", "status": "ONLINE", "children": [
       {"name": "sdg1", "type": "DISK", "guid": "2", "status": "ONLINE", "disk": "sdg", "stats": {}}]}],
     "special": [{"name": "sdh1", "type": "DISK", "guid": "3", "status": "ONLINE", "disk": "sdh", "stats": {}}],
     "cache": [], "spare": [], "dedup": []
   }}
]`

func TestPoolsWithMissingDataAndOtherRoles(t *testing.T) {
	server := newFakeServer(t)
	server.setResult("pool.query", oddPools)
	device, registry := newTestDevice(t, server)

	if err := device.Poll(); err != nil {
		t.Fatal(err)
	}

	host := "host=" + server.host() + ",site=home"
	expectSample(t, registry, "truenas_pool_status", host+",pool=exported,status=WEIRD", 1)
	expectSample(t, registry, "truenas_pool_status", host+",pool=exported,status=ONLINE", 0)
	expectSample(t, registry, "truenas_pool_size_bytes", host+",pool=exported", 0)
	expectSample(t, registry, "truenas_vdev_status", host+",pool=fast,role=log,status=ONLINE,vdev=mirror-1,vdev_type=MIRROR", 1)
	expectSample(t, registry, "truenas_vdev_status", host+",pool=fast,role=special,status=ONLINE,vdev=sdh1,vdev_type=DISK", 1)
	expectSample(t, registry, "truenas_disk_status", host+",disk=sdg,pool=fast,status=ONLINE,vdev=mirror-1", 1)
	if got := samples(t, registry, "truenas_disk_status"); len(got) != 2 {
		t.Errorf("only the disks of pool fast exist, got %v", got)
	}
}
