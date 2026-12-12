package config

import (
	"fmt"
	"os"
	"regexp"
	"time"

	"gopkg.in/yaml.v2"
)

const (
	TRUENAS Type = iota
)

type Type uint8

const truenasTypeString = "TRUENAS"

var (
	typeString = map[Type]string{
		TRUENAS: truenasTypeString,
	}
	stringType = map[string]Type{
		truenasTypeString: TRUENAS,
	}
)

func (t Type) String() string {
	return typeString[t]
}

func (t *Type) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var typeString string
	err := unmarshal(&typeString)
	if err != nil {
		return err
	}

	var ok bool
	*t, ok = stringType[typeString]
	if !ok {
		return fmt.Errorf("invalid type: %s", typeString)
	}

	return nil
}

// envReference matches ${env:NAME} and ${env:NAME:-default}.
var envReference = regexp.MustCompile(`\${env:(?P<Env>[a-zA-Z0-9-_]+)(:-(?P<Default>.+))?}`)

// EnvString is a string that expands an ${env:NAME:-default} reference, so secrets
// can come from the environment while the config file stays public.
type EnvString string

func (e *EnvString) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var str string
	err := unmarshal(&str)
	if err != nil {
		return err
	}

	matches := envReference.FindStringSubmatch(str)
	if len(matches) == 0 {
		*e = EnvString(str)
		return nil
	}

	value, ok := os.LookupEnv(matches[1])
	if !ok {
		value = matches[3]
	}
	*e = EnvString(value)

	return nil
}

type Device struct {
	Type Type `yaml:"type"`
	// Host is a hostname or ip, optionally with a port.
	Host               string    `yaml:"host"`
	APIKey             EnvString `yaml:"api_key"`
	InsecureSkipVerify bool      `yaml:"insecure_skip_verify"`
	// Interval and Timeout fall back to the exporter's defaults when zero.
	Interval time.Duration     `yaml:"interval"`
	Timeout  time.Duration     `yaml:"timeout"`
	Labels   map[string]string `yaml:"labels"`
}

type Config struct {
	Devices []Device `yaml:"devices"`
}

func NewConfigFromContent(filecontent []byte) (*Config, error) {
	c := &Config{}

	err := yaml.Unmarshal(filecontent, c)
	if err != nil {
		return nil, fmt.Errorf("unmarshaling config failed: %w", err)
	}

	return c, nil
}
