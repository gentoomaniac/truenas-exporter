package exporter

import (
	"fmt"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog/log"

	"github.com/gentoomaniac/truenas-exporter/pkg/config"
)

const listenAddress = ":8080"

// Device is one monitored system. Poll refreshes the state its Collector exposes.
type Device interface {
	Name() string
	Interval() time.Duration
	Poll() error
	Collector() prometheus.Collector
}

type Exporter struct {
	config  *config.Config
	devices []Device
}

func New(c *config.Config) *Exporter {
	return &Exporter{config: c}
}

func (e *Exporter) updateDevice(d Device) {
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
		prometheus.MustRegister(dev.Collector())
		go e.updateDevice(dev)
	}

	log.Info().Str("address", listenAddress).Msg("starting server")
	http.Handle("/metrics", promhttp.Handler())
	log.Fatal().Err(http.ListenAndServe(listenAddress, nil)).Msg("server stopped")
}

func (e *Exporter) setupDevices() error {
	for _, dev := range e.config.Devices {
		switch dev.Type {
		default:
			return fmt.Errorf("unknown device: %s", dev.Type)
		}
	}

	return nil
}
