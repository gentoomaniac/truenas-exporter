package config

import (
	"testing"
)

func TestConfigParsesDeviceType(t *testing.T) {
	c, err := NewConfigFromContent([]byte(`
devices:
- type: "TRUENAS"
  labels:
    site: home
`))
	if err != nil {
		t.Fatalf("decoding failed: %s", err)
	}
	if len(c.Devices) != 1 || c.Devices[0].Type != TRUENAS || c.Devices[0].Labels["site"] != "home" {
		t.Errorf("unexpected config: %+v", c)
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
