package main

import (
	"errors"
	"testing"

	"github.com/mailgun/mailgun-go/v5/mtypes"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"prometheus-mailgun-exporter/mocks"
)

// collectUp runs one scrape and returns the value of the mailgun_up metric.
func collectUp(t *testing.T, exporter *Exporter) float64 {
	t.Helper()

	registry := prometheus.NewRegistry()
	require.NoError(t, registry.Register(exporter))
	families, err := registry.Gather()
	require.NoError(t, err)

	for _, family := range families {
		if family.GetName() == "mailgun_up" {
			require.Len(t, family.GetMetric(), 1)
			return family.GetMetric()[0].GetGauge().GetValue()
		}
	}
	t.Fatal("mailgun_up metric was not emitted")
	return 0
}

// A scrape in which one domain's metrics cannot be fetched is not a
// successful scrape, so mailgun_up must be 0 even though the domain list
// itself was fetched and the other domain's metrics are still exported.
func TestExporter_Collect_UpIsZeroWhenDomainMetricsFail(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)
	mockClient.On("GetDomains", mock.Anything).Return([]mtypes.Domain{
		{Name: "ok.example.com", State: "active"},
		{Name: "broken.example.com", State: "active"},
	}, nil)
	mockClient.On("GetMetrics", mock.Anything, "ok.example.com").
		Return(&mtypes.Metrics{AcceptedOutgoingCount: uint64Ptr(3)}, nil)
	mockClient.On("GetMetrics", mock.Anything, "broken.example.com").
		Return(nil, errors.New("analytics API unavailable"))

	exporter := NewExporterWithClient(mockClient)
	assert.Equal(t, float64(0), collectUp(t, exporter))
}

func TestExporter_Collect_UpIsOneWhenAllDomainMetricsSucceed(t *testing.T) {
	mockClient := mocks.NewMockMailgunClient(t)
	mockClient.On("GetDomains", mock.Anything).Return([]mtypes.Domain{
		{Name: "example.com", State: "active"},
	}, nil)
	mockClient.On("GetMetrics", mock.Anything, "example.com").
		Return(&mtypes.Metrics{AcceptedOutgoingCount: uint64Ptr(3)}, nil)

	exporter := NewExporterWithClient(mockClient)
	require.Equal(t, float64(1), collectUp(t, exporter))
}
