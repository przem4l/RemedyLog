package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

const (
	// activeTicketsCacheTTL bounds how often scrapes reach the database.
	activeTicketsCacheTTL = 15 * time.Second
	// activeTicketsQueryTimeout bounds one count query during a scrape.
	activeTicketsQueryTimeout = 2 * time.Second
)

func initMetrics(activeTickets func() float64) (*prometheus.CounterVec, *prometheus.HistogramVec) {
	promauto.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "active_tickets_count",
		Help: "Current number of active (non-resolved/non-closed) tickets",
	}, activeTickets)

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

	return httpRequestsTotal, httpRequestDurationSeconds
}

// activeTicketsCounter is the query behind active_tickets_count.
type activeTicketsCounter interface {
	GetGlobalActiveTicketsCount(ctx context.Context) (int64, error)
}

// activeTicketsGauge reads the global active-ticket count from the database
// for active_tickets_count, so every replica reports the same value. A read
// is reused for ttl, counted from the end of the query. Value holds the
// mutex during the query on purpose: concurrent scrapes wait for that one
// query (at most timeout) instead of each running their own. On a failed
// read the last value is kept and the next read is tried a full ttl later.
type activeTicketsGauge struct {
	db      activeTicketsCounter
	ttl     time.Duration
	timeout time.Duration
	now     func() time.Time
	logger  *slog.Logger

	mu        sync.Mutex
	value     float64
	readAt    time.Time
	hasReadAt bool
}

func newActiveTicketsGauge(db activeTicketsCounter, logger *slog.Logger) *activeTicketsGauge {
	return &activeTicketsGauge{
		db:      db,
		ttl:     activeTicketsCacheTTL,
		timeout: activeTicketsQueryTimeout,
		now:     time.Now,
		logger:  logger,
	}
}

// Value returns the cached count, reading it again once ttl has passed.
func (g *activeTicketsGauge) Value() float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hasReadAt && g.now().Sub(g.readAt) < g.ttl {
		return g.value
	}
	ctx, cancel := context.WithTimeout(context.Background(), g.timeout)
	defer cancel()
	n, err := g.db.GetGlobalActiveTicketsCount(ctx)
	g.readAt, g.hasReadAt = g.now(), true
	if err != nil {
		if g.logger != nil {
			g.logger.Warn("Couldn't read active tickets count; keeping the last value", "error", err)
		}
		return g.value
	}
	g.value = float64(n)
	return g.value
}
