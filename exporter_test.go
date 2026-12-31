package main

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/mailgun/mailgun-go/v5/mtypes"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil/promlint"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"prometheus-mailgun-exporter/mocks"
)

// Helper function to create a uint64 pointer
func uint64Ptr(v uint64) *uint64 {
	return &v
}

type metricSample struct {
	metricType string
	labels     map[string]string
	value      float64
}

func gatherMetrics(t *testing.T, collector prometheus.Collector) map[string][]metricSample {
	t.Helper()
	reg := prometheus.NewRegistry()
	require.NoError(t, reg.Register(collector))
	return gatherFromRegistry(t, reg)
}

func gatherFromRegistry(t *testing.T, reg *prometheus.Registry) map[string][]metricSample {
	t.Helper()
	families, err := reg.Gather()
	require.NoError(t, err)

	result := make(map[string][]metricSample)
	for _, fam := range families {
		metricType := fam.GetType().String()
		for _, m := range fam.GetMetric() {
			labels := make(map[string]string)
			for _, lp := range m.GetLabel() {
				labels[lp.GetName()] = lp.GetValue()
			}
			var val float64
			if g := m.GetGauge(); g != nil {
				val = g.GetValue()
			} else if c := m.GetCounter(); c != nil {
				val = c.GetValue()
			}
			result[fam.GetName()] = append(result[fam.GetName()], metricSample{
				metricType: metricType,
				labels:     labels,
				value:      val,
			})
		}
	}
	return result
}

func assertMetricType(t *testing.T, gathered map[string][]metricSample, name string, wantType string) {
	t.Helper()
	samples, ok := gathered[name]
	require.True(t, ok, "expected metric %s to be present", name)
	require.NotEmpty(t, samples, "expected samples for metric %s", name)
	for _, s := range samples {
		assert.Equal(t, wantType, s.metricType)
	}
}

func collectAndLint(t *testing.T, c prometheus.Collector, metricNames ...string) []promlint.Problem {
	t.Helper()
	reg := prometheus.NewPedanticRegistry()
	require.NoError(t, reg.Register(c))
	families, err := reg.Gather()
	require.NoError(t, err)

	want := make(map[string]bool, len(metricNames))
	for _, name := range metricNames {
		want[name] = true
	}
	filtered := families[:0]
	for _, fam := range families {
		if len(want) == 0 || want[fam.GetName()] {
			filtered = append(filtered, fam)
		}
	}
	if len(want) > 0 {
		require.Len(t, filtered, len(want), "expected all requested metrics to be gathered for linting")
	}
	problems, err := promlint.NewWithMetricFamilies(filtered).Lint()
	require.NoError(t, err)
	return problems
}

func countGatheredMetrics(gathered map[string][]metricSample) int {
	total := 0
	for _, samples := range gathered {
		total += len(samples)
	}
	return total
}

func findMetricValue(t *testing.T, gathered map[string][]metricSample, name string, wantLabels map[string]string) float64 {
	t.Helper()
	samples, ok := gathered[name]
	require.True(t, ok, "expected metric %s to be present", name)
	for _, s := range samples {
		if len(s.labels) != len(wantLabels) {
			continue
		}
		match := true
		for k, v := range wantLabels {
			if s.labels[k] != v {
				match = false
				break
			}
		}
		if match {
			return s.value
		}
	}
	t.Fatalf("metric %s with labels %v not found in %v", name, wantLabels, samples)
	return 0
}

func TestNewExporterWithClient(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)
	exporter := NewExporterWithClient(mockClient)

	assert.NotNil(t, exporter)
	assert.NotNil(t, exporter.mg)
	assert.NotNil(t, exporter.up)
	assert.NotNil(t, exporter.accepted)
	assert.NotNil(t, exporter.domainScrapeSuccess)
	assert.NotNil(t, exporter.scrapeErrors)
}

func TestExporter_Describe(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)
	exporter := NewExporterWithClient(mockClient)

	ch := make(chan *prometheus.Desc, 20)
	exporter.Describe(ch)
	close(ch)

	var descs []*prometheus.Desc
	for desc := range ch {
		descs = append(descs, desc)
	}

	assert.Len(t, descs, 13)

	reg := prometheus.NewRegistry()
	assert.NoError(t, reg.Register(exporter))
}

func TestExporter_Collect_Success(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)

	// Setup mock expectations
	domains := []mtypes.Domain{
		{Name: "example.com", State: "active"},
		{Name: "test.com", State: "disabled"},
	}
	mockClient.On("GetDomains", mock.Anything).Return(domains, nil)

	metrics := &mtypes.Metrics{
		AcceptedIncomingCount:        uint64Ptr(100),
		AcceptedOutgoingCount:        uint64Ptr(200),
		ClickedCount:                 uint64Ptr(50),
		ComplainedCount:              uint64Ptr(5),
		DeliveredHTTPCount:           uint64Ptr(80),
		DeliveredSMTPCount:           uint64Ptr(120),
		HardBouncesCount:             uint64Ptr(10),
		DelayedBounceCount:           uint64Ptr(2),
		SuppressedBouncesCount:       uint64Ptr(3),
		SuppressedComplaintsCount:    uint64Ptr(1),
		SuppressedUnsubscribedCount:  uint64Ptr(4),
		SoftBouncesCount:             uint64Ptr(8),
		TemporaryFailedESPBlockCount: uint64Ptr(7),
		OpenedCount:                  uint64Ptr(150),
		StoredCount:                  uint64Ptr(25),
		UnsubscribedCount:            uint64Ptr(15),
	}
	mockClient.On("GetMetrics", mock.Anything, "example.com").Return(metrics, nil)
	mockClient.On("GetMetrics", mock.Anything, "test.com").Return(metrics, nil)

	exporter := NewExporterWithClient(mockClient)
	gathered := gatherMetrics(t, exporter)

	// Per domain: state(1) + domain_scrape_success(1) + accepted(2) + clicked(1) + complained(1) + delivered(2) +
	//             failed_permanent(6) + failed_temporary(1) + opened(1) + stored(1) + unsubscribed(1) = 18
	// 2 domains * 18 = 36, plus 'up' (1) + 'scrape_errors_total' (1) = 38
	assert.Equal(t, 38, countGatheredMetrics(gathered))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_up", nil))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_domain_scrape_success", map[string]string{"name": "example.com"}))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_domain_scrape_success", map[string]string{"name": "test.com"}))
	assert.Equal(t, 0.0, findMetricValue(t, gathered, "mailgun_scrape_errors_total", nil))
	assertMetricType(t, gathered, "mailgun_up", "GAUGE")
	assertMetricType(t, gathered, "mailgun_domain_scrape_success", "GAUGE")
	assertMetricType(t, gathered, "mailgun_scrape_errors_total", "COUNTER")

	problems := collectAndLint(t, exporter, "mailgun_domain_scrape_success", "mailgun_scrape_errors_total")
	assert.Empty(t, problems)
}

func TestExporter_Collect_GetDomainsError(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)

	// Setup mock to return error
	mockClient.On("GetDomains", mock.Anything).Return(nil, errors.New("API error"))

	exporter := NewExporterWithClient(mockClient)
	gathered := gatherMetrics(t, exporter)

	assert.Equal(t, 2, countGatheredMetrics(gathered))
	assert.Equal(t, 0.0, findMetricValue(t, gathered, "mailgun_up", nil))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_scrape_errors_total", nil))
}

func TestExporter_Collect_GetMetricsError(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)

	// Setup mock expectations
	domains := []mtypes.Domain{
		{Name: "example.com", State: "active"},
	}
	mockClient.On("GetDomains", mock.Anything).Return(domains, nil)
	mockClient.On("GetMetrics", mock.Anything, "example.com").Return(nil, errors.New("metrics error"))

	exporter := NewExporterWithClient(mockClient)
	gathered := gatherMetrics(t, exporter)

	assert.Equal(t, 4, countGatheredMetrics(gathered))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_up", nil))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_domain_state", map[string]string{"name": "example.com"}))
	assert.Equal(t, 0.0, findMetricValue(t, gathered, "mailgun_domain_scrape_success", map[string]string{"name": "example.com"}))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_scrape_errors_total", nil))
}

func TestExporter_Collect_PartialGetMetricsError(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)

	domains := []mtypes.Domain{
		{Name: "healthy.com", State: "active"},
		{Name: "failing.com", State: "active"},
	}
	mockClient.On("GetDomains", mock.Anything).Return(domains, nil)
	mockClient.On("GetMetrics", mock.Anything, "healthy.com").Return(&mtypes.Metrics{
		AcceptedIncomingCount: uint64Ptr(42),
		AcceptedOutgoingCount: uint64Ptr(7),
	}, nil)
	mockClient.On("GetMetrics", mock.Anything, "failing.com").Return(nil, errors.New("metrics error"))

	exporter := NewExporterWithClient(mockClient)
	gathered := gatherMetrics(t, exporter)

	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_up", nil))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_scrape_errors_total", nil))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_domain_scrape_success", map[string]string{"name": "healthy.com"}))
	assert.Equal(t, 0.0, findMetricValue(t, gathered, "mailgun_domain_scrape_success", map[string]string{"name": "failing.com"}))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_domain_state", map[string]string{"name": "failing.com"}))
	assert.Equal(t, 42.0, findMetricValue(t, gathered, "mailgun_domain_stats_accepted", map[string]string{"name": "healthy.com", "type": "incoming"}))

	for name, samples := range gathered {
		if strings.HasPrefix(name, "mailgun_domain_stats_") {
			for _, s := range samples {
				assert.NotEqual(t, "failing.com", s.labels["name"], "unexpected stats metric %s for failing domain", name)
			}
		}
	}
}

func TestExporter_Collect_ScrapeErrorsAccumulate(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)
	exporter := NewExporterWithClient(mockClient)

	reg := prometheus.NewRegistry()
	require.NoError(t, reg.Register(exporter))

	t.Run("all succeed leaves counter at 0", func(t *testing.T) {
		mockClient.On("GetDomains", mock.Anything).Return([]mtypes.Domain{{Name: "a.com", State: "active"}}, nil).Once()
		mockClient.On("GetMetrics", mock.Anything, "a.com").Return(&mtypes.Metrics{}, nil).Once()
		g := gatherFromRegistry(t, reg)
		assert.Equal(t, 1.0, findMetricValue(t, g, "mailgun_up", nil))
		assert.Equal(t, 0.0, findMetricValue(t, g, "mailgun_scrape_errors_total", nil))
	})

	t.Run("GetDomains fails increments by 1", func(t *testing.T) {
		mockClient.On("GetDomains", mock.Anything).Return(nil, errors.New("API error")).Once()
		g := gatherFromRegistry(t, reg)
		assert.Equal(t, 0.0, findMetricValue(t, g, "mailgun_up", nil))
		assert.Equal(t, 1.0, findMetricValue(t, g, "mailgun_scrape_errors_total", nil))
	})

	t.Run("two GetMetrics failures increment by 2", func(t *testing.T) {
		mockClient.On("GetDomains", mock.Anything).Return([]mtypes.Domain{
			{Name: "a.com", State: "active"},
			{Name: "b.com", State: "active"},
			{Name: "c.com", State: "active"},
		}, nil).Once()
		mockClient.On("GetMetrics", mock.Anything, "a.com").Return(&mtypes.Metrics{}, nil).Once()
		mockClient.On("GetMetrics", mock.Anything, "b.com").Return(nil, errors.New("metrics error")).Once()
		mockClient.On("GetMetrics", mock.Anything, "c.com").Return(nil, errors.New("metrics error")).Once()
		g := gatherFromRegistry(t, reg)
		assert.Equal(t, 1.0, findMetricValue(t, g, "mailgun_up", nil))
		assert.Equal(t, 3.0, findMetricValue(t, g, "mailgun_scrape_errors_total", nil))
	})

	t.Run("subsequent success keeps counter at 3", func(t *testing.T) {
		mockClient.On("GetDomains", mock.Anything).Return([]mtypes.Domain{{Name: "a.com", State: "active"}}, nil).Once()
		mockClient.On("GetMetrics", mock.Anything, "a.com").Return(&mtypes.Metrics{}, nil).Once()
		g := gatherFromRegistry(t, reg)
		assert.Equal(t, 1.0, findMetricValue(t, g, "mailgun_up", nil))
		assert.Equal(t, 3.0, findMetricValue(t, g, "mailgun_scrape_errors_total", nil))
	})
}

func TestExporter_Collect_NoDomains(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)
	mockClient.On("GetDomains", mock.Anything).Return([]mtypes.Domain{}, nil)

	exporter := NewExporterWithClient(mockClient)
	gathered := gatherMetrics(t, exporter)

	assert.Equal(t, 2, countGatheredMetrics(gathered))
	assert.Equal(t, 1.0, findMetricValue(t, gathered, "mailgun_up", nil))
	assert.Equal(t, 0.0, findMetricValue(t, gathered, "mailgun_scrape_errors_total", nil))
	assert.NotContains(t, gathered, "mailgun_domain_scrape_success")
}

func TestExporter_Collect_Concurrent(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)
	mockClient.On("GetDomains", mock.Anything).Return([]mtypes.Domain{
		{Name: "healthy.com", State: "active"},
		{Name: "failing.com", State: "active"},
	}, nil)
	mockClient.On("GetMetrics", mock.Anything, "healthy.com").Return(&mtypes.Metrics{}, nil)
	mockClient.On("GetMetrics", mock.Anything, "failing.com").Return(nil, errors.New("metrics error"))

	exporter := NewExporterWithClient(mockClient)
	reg := prometheus.NewRegistry()
	require.NoError(t, reg.Register(exporter))

	const workers = 10
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = reg.Gather()
		}(i)
	}
	wg.Wait()

	for _, err := range errs {
		require.NoError(t, err)
	}
	g := gatherFromRegistry(t, reg)
	assert.Equal(t, float64(workers+1), findMetricValue(t, g, "mailgun_scrape_errors_total", nil))
}

func TestExporter_Collect_DomainState(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)

	domains := []mtypes.Domain{
		{Name: "active.com", State: "active"},
		{Name: "disabled.com", State: "disabled"},
	}
	mockClient.On("GetDomains", mock.Anything).Return(domains, nil)
	mockClient.On("GetMetrics", mock.Anything, mock.Anything).Return(&mtypes.Metrics{}, nil)

	exporter := NewExporterWithClient(mockClient)

	ch := make(chan prometheus.Metric, 100)
	exporter.Collect(ch)
	close(ch)

	// Collect all metrics
	var stateMetrics []prometheus.Metric
	for m := range ch {
		desc := m.Desc()
		if desc.String() != "" && strings.Contains(desc.String(), "domain_state") {
			stateMetrics = append(stateMetrics, m)
		}
	}

	// Should have 2 state metrics (one per domain)
	assert.Len(t, stateMetrics, 2)
}

func TestExporter_Collect_NilMetricValues(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)

	domains := []mtypes.Domain{
		{Name: "example.com", State: "active"},
	}
	mockClient.On("GetDomains", mock.Anything).Return(domains, nil)
	// Return metrics with all nil values
	mockClient.On("GetMetrics", mock.Anything, "example.com").Return(&mtypes.Metrics{}, nil)

	exporter := NewExporterWithClient(mockClient)

	ch := make(chan prometheus.Metric, 100)
	// Should not panic with nil metric values
	assert.NotPanics(t, func() {
		exporter.Collect(ch)
		close(ch)
	})
}
