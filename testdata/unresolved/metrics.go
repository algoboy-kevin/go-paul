// Package broken is a fixture for the Go extractor's hard failure: two of its
// metric names are built at run time, so paul cannot know them statically and must
// refuse to write a registry rather than skip them.
package broken

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

const venueLabel = "venue"

var (
	dynamic = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: "mm",
		Name:      fmt.Sprintf("mm_%s_usd", "exposure"),
		Help:      "Exposure by venue.",
	}, []string{venueLabel})

	labels = []string{"symbol", "side"}

	dynamicLabels = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "mm",
		Name:      "quote_total",
		Help:      "Quotes by symbol and side.",
	}, labels)
)
