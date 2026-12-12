package truenas

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

const testAPIKey = "1-secret"

// degradedPools mimics a pool.query result of TrueNAS 25.04: tank is DEGRADED because
// one disk of its first mirror was removed (its disk name is null, the name is the guid).
const degradedPools = `[
  {
    "id": 1, "name": "tank", "guid": "1111", "path": "/mnt/tank",
    "status": "DEGRADED", "healthy": false, "warning": true,
    "size": 1000, "allocated": 850, "free": 150,
    "scan": {
      "function": "SCRUB", "state": "FINISHED", "percentage": 100.0, "errors": 2,
      "start_time": {"$date": 1765000000000}, "end_time": {"$date": 1765003600000}
    },
    "topology": {
      "data": [
        {
          "name": "mirror-0", "type": "MIRROR", "path": null, "guid": "2001", "status": "DEGRADED",
          "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0},
          "children": [
            {"name": "sda2", "type": "DISK", "path": "/dev/sda2", "guid": "3001", "status": "ONLINE", "disk": "sda",
             "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []},
            {"name": "4001", "type": "DISK", "path": "/dev/sdb2", "guid": "4001", "status": "REMOVED", "disk": null,
             "stats": {"read_errors": 3, "write_errors": 4, "checksum_errors": 5}, "children": []}
          ]
        },
        {
          "name": "mirror-1", "type": "MIRROR", "path": null, "guid": "2002", "status": "ONLINE",
          "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0},
          "children": [
            {"name": "sdc2", "type": "DISK", "path": "/dev/sdc2", "guid": "3003", "status": "ONLINE", "disk": "sdc",
             "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []},
            {"name": "sdd2", "type": "DISK", "path": "/dev/sdd2", "guid": "3004", "status": "ONLINE", "disk": "sdd",
             "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []}
          ]
        }
      ],
      "cache": [
        {"name": "nvme0n1p1", "type": "DISK", "path": "/dev/nvme0n1p1", "guid": "5001", "status": "ONLINE", "disk": "nvme0n1",
         "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []}
      ],
      "log": [], "spare": [], "special": [], "dedup": []
    }
  },
  {
    "id": 2, "name": "boot-pool", "guid": "9999", "path": "/",
    "status": "ONLINE", "healthy": true, "warning": false,
    "size": 100, "allocated": 10, "free": 90, "scan": null,
    "topology": {
      "data": [
        {"name": "sde3", "type": "DISK", "path": "/dev/sde3", "guid": "6001", "status": "ONLINE", "disk": "sde",
         "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []}
      ],
      "cache": [], "log": [], "spare": [], "special": [], "dedup": []
    }
  }
]`

const testAlerts = `[
  {"uuid": "a", "klass": "ScrubFinished", "level": "INFO", "dismissed": false, "text": "scrub done"},
  {"uuid": "b", "klass": "VolumeStatus", "level": "CRITICAL", "dismissed": false, "text": "pool degraded"},
  {"uuid": "c", "klass": "VolumeStatus", "level": "CRITICAL", "dismissed": false, "text": "another pool degraded"},
  {"uuid": "d", "klass": "NTPHealthCheck", "level": "WARNING", "dismissed": true, "text": "ntp"}
]`

const testSystemInfo = `{"version": "TrueNAS-SCALE-25.04.2", "hostname": "nas", "uptime_seconds": 12.5}`

// fakeServer is a TrueNAS websocket API that answers from canned JSON results.
type fakeServer struct {
	*httptest.Server

	mu      sync.Mutex
	results map[string]string
	// logins counts accepted auth.login_with_api_key calls.
	logins int
	// failMethods makes the listed methods answer with a JSON-RPC error.
	failMethods map[string]bool
	conns       []*websocket.Conn
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()

	s := &fakeServer{
		results: map[string]string{
			"pool.query":  degradedPools,
			"alert.list":  testAlerts,
			"system.info": testSystemInfo,
		},
		failMethods: map[string]bool{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/current", s.serve)
	s.Server = httptest.NewTLSServer(mux)
	t.Cleanup(s.Close)

	return s
}

// host is what a device config would carry as host.
func (s *fakeServer) host() string {
	return strings.TrimPrefix(s.URL, "https://")
}

func (s *fakeServer) setResult(method, result string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results[method] = result
}

func (s *fakeServer) setFailing(method string, failing bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failMethods[method] = failing
}

// dropConnections kills every open websocket, like a TrueNAS reboot would.
func (s *fakeServer) dropConnections() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, conn := range s.conns {
		_ = conn.CloseNow()
	}
	s.conns = nil
}

func (s *fakeServer) loginCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logins
}

func (s *fakeServer) serve(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

	s.mu.Lock()
	s.conns = append(s.conns, conn)
	s.mu.Unlock()

	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}

		var req struct {
			ID     int               `json:"id"`
			Method string            `json:"method"`
			Params []json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(data, &req); err != nil {
			return
		}

		reply := s.answer(req.ID, req.Method, req.Params)
		if err := conn.Write(r.Context(), websocket.MessageText, []byte(reply)); err != nil {
			return
		}
	}
}

func (s *fakeServer) answer(id int, method string, params []json.RawMessage) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	idJSON, _ := json.Marshal(id)
	envelope := func(body string) string {
		return `{"jsonrpc":"2.0","id":` + string(idJSON) + `,` + body + `}`
	}

	if method == "auth.login_with_api_key" {
		if len(params) == 1 && string(params[0]) == `"`+testAPIKey+`"` {
			s.logins++
			return envelope(`"result":true`)
		}
		return envelope(`"result":false`)
	}
	if s.failMethods[method] {
		return envelope(`"error":{"code":-32601,"message":"Method not found"}`)
	}
	result, ok := s.results[method]
	if !ok {
		return envelope(`"error":{"code":-32601,"message":"Method not found"}`)
	}

	return envelope(`"result":` + result)
}
