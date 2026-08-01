package main

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

func initMetrics() (prometheus.Gauge, *prometheus.CounterVec, *prometheus.HistogramVec) {
	activeTicketsGauge := promauto.NewGauge(prometheus.GaugeOpts{
		Name: "active_tickets_count",
		Help: "Current number of active (non-resolved/non-closed) tickets",
	})

	httpRequestsTotal := promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests",
		},
		[]string{"method", "path", "status"},
	)

	httpRequestDurationSeconds := promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "Duration of HTTP requests in seconds",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"method", "path"},
	)

	return activeTicketsGauge, httpRequestsTotal, httpRequestDurationSeconds
}
