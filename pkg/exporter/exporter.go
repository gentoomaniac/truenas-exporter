package exporter

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog/log"

	"github.com/gentoomaniac/truenas-exporter/pkg/config"
	"github.com/gentoomaniac/truenas-exporter/pkg/truenas"
)

const (
	listenAddress   = ":8080"
	defaultInterval = time.Minute
	defaultTimeout  = 30 * time.Second
)

type Exporter struct {
	config  *config.Config
	devices []*truenas.Device
}

func New(c *config.Config) *Exporter {
	return &Exporter{config: c}
}

func (e *Exporter) updateDevice(d *truenas.Device) {
	ticker := time.NewTicker(d.Interval())
	defer ticker.Stop()

	for {
		if err := d.Poll(); err != nil {
			log.Error().Err(err).Str("device", d.Name()).Msg("poll failed")
		} else {
			log.Debug().Str("device", d.Name()).Msg("polled")
		}
		<-ticker.C
	}
}

func (e *Exporter) Run() {
	if err := e.setupDevices(); err != nil {
		log.Fatal().Err(err).Msg("")
	}
	log.Debug().Msg("finished setting up devices")

	for _, dev := range e.devices {
		prometheus.MustRegister(dev)
		go e.updateDevice(dev)
	}

	log.Info().Str("address", listenAddress).Msg("starting server")
	http.Handle("/metrics", promhttp.Handler())
	log.Fatal().Err(http.ListenAndServe(listenAddress, nil)).Msg("server stopped")
}

func durationOr(value, fallback time.Duration) time.Duration {
	if value == 0 {
		return fallback
	}

	return value
}

func (e *Exporter) setupDevices() error {
	if len(e.config.Devices) == 0 {
		return errors.New("no devices configured")
	}

	for _, dev := range e.config.Devices {
		switch dev.Type {
		case config.TRUENAS:
			if dev.Host == "" || dev.APIKey == "" {
				return errors.New("TRUENAS devices need host and api_key")
			}
			if dev.Interval < 0 || dev.Timeout < 0 {
				return errors.New("interval and timeout must not be negative")
			}
			e.devices = append(e.devices, truenas.NewDevice(truenas.DeviceConfig{
				Host:               dev.Host,
				APIKey:             string(dev.APIKey),
				InsecureSkipVerify: dev.InsecureSkipVerify,
				Interval:           durationOr(dev.Interval, defaultInterval),
				Timeout:            durationOr(dev.Timeout, defaultTimeout),
				Labels:             dev.Labels,
			}))
		default:
			return fmt.Errorf("unknown device: %s", dev.Type)
		}
	}

	return nil
}
