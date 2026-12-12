package config

import (
	"testing"
	"time"
)

func TestConfigParsesDeviceType(t *testing.T) {
	c, err := NewConfigFromContent([]byte(`
devices:
- type: "TRUENAS"
  host: "10.1.1.5"
  api_key: "${env:TRUENAS_TEST_KEY:-fallback-key}"
  insecure_skip_verify: true
  interval: 90s
  labels:
    site: home
`))
	if err != nil {
		t.Fatalf("decoding failed: %s", err)
	}
	if len(c.Devices) != 1 {
		t.Fatalf("unexpected config: %+v", c)
	}
	d := c.Devices[0]
	if d.Type != TRUENAS || d.Host != "10.1.1.5" || d.APIKey != "fallback-key" || !d.InsecureSkipVerify ||
		d.Interval != 90*time.Second || d.Labels["site"] != "home" {
		t.Errorf("unexpected device: %+v", d)
	}
}

func TestConfigRejectsUnknownType(t *testing.T) {
	_, err := NewConfigFromContent([]byte("devices:\n- type: \"TOASTER\"\n"))
	if err == nil {
		t.Error("expected an error for an unknown type")
	}
}

func TestEnvString(t *testing.T) {
	t.Setenv("TRUENAS_TEST_SET", "from-env")

	tests := map[string]string{
		"${env:TRUENAS_TEST_SET}":             "from-env",
		"${env:TRUENAS_TEST_SET:-fallback}":   "from-env",
		"${env:TRUENAS_TEST_UNSET:-fallback}": "fallback",
		"${env:TRUENAS_TEST_UNSET}":           "",
		"plain":                               "plain",
	}
	for input, want := range tests {
		var got EnvString
		err := got.UnmarshalYAML(func(v interface{}) error {
			*v.(*string) = input
			return nil
		})
		if err != nil || string(got) != want {
			t.Errorf("%q: got %q (err %v), want %q", input, got, err, want)
		}
	}
}
