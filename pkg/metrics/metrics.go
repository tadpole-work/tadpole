package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

type Metrics struct {
	Registry      *prometheus.Registry
	Requests      *prometheus.CounterVec
	CrawlDuration *prometheus.HistogramVec
	JobsUpserted  *prometheus.CounterVec
	JobsUnlocated prometheus.Counter
	Freshness     prometheus.Gauge
	LastRunAge    prometheus.Gauge
	FeedChanges   prometheus.Gauge
}

func New() *Metrics {
	m := &Metrics{
		Registry: prometheus.NewRegistry(),
		Requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "crawl_requests_total", Help: "Company crawls by ATS and result status.",
		}, []string{"ats", "status"}),
		CrawlDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "crawl_duration_seconds", Help: "Time to crawl one company.",
			Buckets: prometheus.ExponentialBuckets(0.05, 2, 10),
		}, []string{"ats"}),
		JobsUpserted: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "jobs_upserted_total", Help: "Jobs written, by whether they were new or updated.",
		}, []string{"kind"}),
		JobsUnlocated: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "jobs_unlocated_total", Help: "Jobs whose location matched no gazetteer entry.",
		}),
		Freshness: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "feed_freshness_ratio", Help: "Share of enabled employers crawled within the last 3 hours.",
		}),
		LastRunAge: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "crawl_last_finished_age_seconds", Help: "Seconds since the last crawl run finished.",
		}),
		FeedChanges: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "feed_changelog_rows", Help: "Rows kept in the feed changelog.",
		}),
	}
	m.Registry.MustRegister(m.Requests, m.CrawlDuration, m.JobsUpserted, m.JobsUnlocated, m.Freshness, m.LastRunAge, m.FeedChanges,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return m
}
